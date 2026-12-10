# goroutine

- worker pool (internal/worker/pool.go:47): a fixed number of goroutines consume jobs from a channel, instead of spawning one goroutine per job, to bound concurrency pressure on downstream resources
- HTTP server (internal/httpserver/server.go:89): ListenAndServe runs in its own goroutine, while the main goroutine watches ctx.Done() to perform graceful shutdown
- main.go (cmd/api/main.go:110): the shutdown logic runs pool.Shutdown() in a goroutine, paired with select to implement a timeout
- Load test tool (test/load/main.go:35): spawns many concurrent goroutines to simulate concurrent order placement requests

The highlight of this project is that these concurrency mechanisms must be correct under race conditions.

## Deep dive

- What is goroutine

- goroutine with thread

- when to use
Use a goroutine when an operation would block, and you want other work to keep running while it's blocked.

- When not to use
Small, purely CPU-bound tasks that don't need parallelism
