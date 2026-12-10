# Project structure

```txt
/cmd/<app-name>/main.go   # entry point, wiring only, no business logic
/internal/                # business logic, compiler-enforced: cannot be imported by other modules
/pkg/                     # optional, library code meant for external reuse
/api/                      # API definitions (proto, OpenAPI schema)
/configs/                  # config file templates
/test/                     # extra tests/tools outside _test.go (e.g. load tests, integration tests)
/scripts/                  # build, install, analysis scripts
go.mod 
go.sum
```

- Each subdirectory under cmd/ corresponds to one executable; it only does wiring (dependency injection) — business logic must not leak in here.

- internal/ is a compiler-enforced boundary: it can only be imported by code within the same module, which naturally prevents external misuse of internal implementation details.

- Business logic is organized by domain, not by technical layer (controllers/models/views) — e.g. internal/order, internal/inventory, not internal/handlers, internal/models.

- There's no generic pkg/ unless code genuinely needs to be reused by external projects; overusing pkg/ is a common anti-pattern.

- Avoid Java-style layered directories (internal/service, internal/repository, internal/controller) — the Go community favors vertical slicing by business domain instead.

## Modules

- Entry point: cmd/api/main.go, wires up dependencies and starts the HTTP server
- inventory: stock decrement, supports MemoryStore (single instance, in-memory + CAS/lock) and RedisStore (multi-instance, Lua script guarantees atomicity), unified behind the inventory.Store interface
- order: order service, uses singleflight.Group + sync.Map to guarantee that concurrent retries of the same Idempotency-Key decrement stock exactly once and trigger exactly one async notification
- worker: fixed-size worker pool, processes post-order notification jobs asynchronously
- ratelimit: per-IP rate-limiting middleware
- httpserver: routing + middleware (rate limiting → logging) + graceful shutdown
- observability: logging, Prometheus metrics
