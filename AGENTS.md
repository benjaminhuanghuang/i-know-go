# AGENTS.md

This file is for AI coding agents working in this repo. For background
and architecture, see [README.md](README.md); this file only covers
operational rules and invariants agents must respect.

## What this is

A flash-sale / inventory-decrement system whose core purpose is to
demonstrate Go's engineering strength under high concurrency (see the
"Concurrency techniques at a glance" table in the README). When
changing code, prioritize concurrency correctness over feature
sprawl — the whole point of this project is that every concurrent
section holds up under `-race` and a concurrent load test.

## Build / test / run

```bash
go build ./...
go vet ./...
gofmt -l .                 # should print nothing; if it does, run gofmt -w .
go test -race ./...        # must use -race, this is a hard line for this project
```

Verify end-to-end no-oversell behavior (required by hand after touching
inventory/order/httpserver):

```bash
go run ./cmd/api &
go run ./test/load -concurrency 1000
# expected: success exactly equals STOCK (default 100), never more or fewer
```

After making changes, stop and let the user review the diff. Do not
auto-commit; do not add any Co-Authored-By or AI attribution lines to
commit messages or PR descriptions.

## Invariants (must not be broken)

1. **No overselling**: under any level of concurrency, the total number
   of successful `inventory.Store.Decrement` calls must never exceed
   the initial stock. After touching `MemoryStore`/`RedisStore`, run
   the concurrent test in
   `internal/inventory/inventory_test.go`.
2. **Idempotency**: no matter how many times the same
   `Idempotency-Key` is retried concurrently, it should decrement stock
   and trigger an async notification exactly once. This relies on
   `order.Service`'s `singleflight.Group` + `sync.Map`; don't bypass
   them to call `inventory.Store` directly.
3. **No goroutine leaks from the worker pool**:
   `worker.Pool.Shutdown()` must only return after `close(jobs)` has
   happened. When adding new call sites, watch the order of `Submit`
   and `Shutdown` calls — stop calling `Submit` before shutting down,
   or `Shutdown` will panic on a closed channel.
4. **`context` propagation end-to-end**: any new cross-goroutine or
   network call must accept and honor `context.Context` (timeout,
   cancellation); don't short-circuit an upstream cancellation signal
   with a bare `context.Background()`.
5. **Watch `defer` ordering when cleaning up in tests**: `defer` is
   LIFO — if one deferred cleanup depends on another running first
   (e.g. unblocking a goroutine before calling Shutdown on its pool),
   write it as an explicit sequence of calls instead of two defers.
   This bit us for real in
   `internal/worker/pool_test.go` (a wrong defer order caused a
   deadlock that only failed after a 10-minute test timeout).

## Directory conventions

- `internal/*`: business logic, not exposed externally; nothing outside
  `cmd/` should depend on it
- `cmd/api`: the single binary entry point, only wires up dependencies,
  no business logic
- `test/load`: a concurrent load-test tool separate from unit tests,
  verifying the core invariants; deliberately not named `_test.go` so
  `go test` doesn't run it
- Any new inventory backend (e.g. a different distributed-lock
  implementation) must implement the `inventory.Store` interface and be
  wired in via `newStore` in `cmd/api/main.go`; `order.Service` should
  stay unaware of the concrete backend

## Code style

- No comments by default; only add one when explaining "why", not
  "what" (e.g. why CAS instead of a Mutex, why defer ordering matters
  here)
- No refactoring/abstraction beyond what the task requires; three lines
  of duplication beats one premature abstraction
- All code and comments are in English
