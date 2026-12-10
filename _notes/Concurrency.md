# Concurrency

Which concurrency primitives does this project use

| Primitive | Location | Purpose |
| --- | --- | --- |
| `atomic.Int64` + CAS | inventory.go:48 | MemoryStore stock decrement, lock-free compare-and-swap to prevent overselling |
| `sync.Map` | order.go:58 | Idempotency cache: Idempotency-Key → Order |
| `sync.Map` | limiter.go:20 | Per-IP rate limiter instances (read-heavy workload) |
| `sync.Mutex` | limiter.go:32 | Protects a single rate limiter entry's internal state |
| `singleflight.Group` | order.go:52 | Collapses concurrent duplicate order requests for the same key into one execution |
| `sync.WaitGroup` | pool.go:28 | Worker pool waits for all worker goroutines to exit |
| `chan T` (buffered) | pool.go:24 | Worker pool's job queue, also provides backpressure |
| `chan error`/`chan struct{}` | server.go:88, main.go:109 | Carries async results/completion signals back to the main flow |
| `select` | server.go:95, pool.go:65, main.go:115 | Multiplexed waiting: error vs. cancellation, enqueue vs. ctx cancellation, completion vs. timeout |
| `context.WithTimeout`/`WithValue` | server.go:99, logging.go:24 | Timeout control, request ID propagation |
