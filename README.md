# I Know Go for Backend

A flash-sale / inventory-decrement system built to demonstrate Go backend
engineering under high concurrency: no overselling, no underselling,
rate limiting, graceful shutdown, and observability.

## Feature

- Order placement: `POST /items/{id}/orders`, idempotent via an
  `Idempotency-Key` header
- Stock decrement: in-memory CAS implementation (single instance) /
  Redis Lua script implementation (multi-instance) — both implement the
  same pluggable `inventory.Store` interface
- Rate limiting: per-IP token bucket, protecting the worker pool / DB
  downstream
- Async tasks: a fixed-concurrency worker pool handles post-order
  notifications/auditing
- Observability: `slog` JSON structured logging + Prometheus metrics
  (QPS, latency, order outcome breakdown)
- Graceful shutdown: on SIGINT/SIGTERM, stop accepting new requests,
  drain the worker pool, then exit

## Engineering

### Concurrency techniques at a glance

| Technique | Location | Problem it solves |
|---|---|---|
| `atomic.Int64` + CAS spin | [internal/inventory/inventory.go](internal/inventory/inventory.go) | Lock-free stock decrement on a single instance, preventing oversell |
| Redis `EVAL` Lua script | [internal/inventory/redis_store.go](internal/inventory/redis_store.go) | Atomic cross-process stock decrement across multiple instances |
| `golang.org/x/sync/singleflight` | [internal/order/order.go](internal/order/order.go) | Collapses concurrent duplicate requests for the same idempotency key into one execution |
| `sync.Map` | [internal/order/order.go](internal/order/order.go), [internal/ratelimit/limiter.go](internal/ratelimit/limiter.go) | Preferred over Mutex+map in read-heavy, write-light scenarios |
| Fixed-size worker pool + buffered channel | [internal/worker/pool.go](internal/worker/pool.go) | Backpressure for async tasks instead of unbounded goroutine spawning |
| `golang.org/x/time/rate` | [internal/ratelimit/limiter.go](internal/ratelimit/limiter.go) | Per-IP rate limiting |
| `context` timeout/cancellation propagation | across all layers | Give up queuing/downstream calls promptly once a request times out |
| `signal.NotifyContext` + graceful shutdown | [cmd/api/main.go](cmd/api/main.go) | No dropped in-flight requests/tasks on shutdown |

### Directory layout

```text
cmd/api              # Entry point, wires up dependencies
internal/order       # Order business logic: idempotency + stock decrement + async notification
internal/inventory   # Stock decrement: MemoryStore / RedisStore
internal/ratelimit   # Per-IP rate-limiting middleware
internal/worker      # Generic worker pool
internal/httpserver  # Routing, middleware, graceful shutdown
internal/observability # Logging, Prometheus metrics
test/load            # Concurrent load-test tool, verifies no oversell
deploy               # Dockerfile, docker-compose
```

## Running it

```bash
go run ./cmd/api
# in another terminal, verify no oversell: 100 in stock, 1000 concurrent orders
go run ./test/load -concurrency 1000
```

The default rate limit is 50 rps / 100 burst per IP, and the load test
runs from a single local IP. If you want to observe "no oversell"
rather than "mostly rate-limited", raise the rate-limit thresholds:

```bash
RATE_LIMIT_BURST=2000 RATE_LIMIT_RPS=2000 go run ./cmd/api
```

Expected output: `success=100` (exactly equal to stock), with the rest
being `out_of_stock` or `rate_limited`.

### With Docker Compose (includes Redis, to verify cross-instance atomic decrement)

```bash
docker compose -f deploy/docker-compose.yml up --build
```

### Tests

```bash
go test -race ./...
```

Key tests:

- [internal/inventory/inventory_test.go](internal/inventory/inventory_test.go): 100 in stock, 1000 goroutines competing concurrently, asserts successes equal exactly 100
- [internal/order/order_test.go](internal/order/order_test.go): 50 concurrent retries of the same idempotency key only decrement stock once
- [internal/worker/pool_test.go](internal/worker/pool_test.go): worker pool job processing and graceful shutdown

### Metrics

`GET /metrics`, ready to be scraped by Prometheus.
