// Package worker implements a generic fixed-concurrency task pool.
//
// After a flash-sale order succeeds, "slow operations" like sending
// notifications, writing audit logs, or calling downstream services
// shouldn't block the HTTP request. They're instead dropped into this
// pool to run asynchronously, with a fixed number of goroutines (rather
// than spawning one goroutine per task) to bound the concurrency pressure
// on downstream resources.
package worker

import (
	"context"
	"log/slog"
	"sync"
)

// Handler processes a single job; the returned error is only used for
// logging and is never retried (retry policy is left to the caller to
// implement inside Handler, keeping the pool itself simple).
type Handler[T any] func(ctx context.Context, job T) error

// Pool is a fixed-size worker pool for jobs of type T.
type Pool[T any] struct {
	jobs    chan T
	handler Handler[T]
	log     *slog.Logger

	wg sync.WaitGroup
}

// New creates a task pool with n workers and a queue of length
// queueSize. queueSize determines the amount of "backpressure" buffering:
// when the queue is full, Submit blocks — this is intentional, since
// letting the upstream feel the pressure is better than piling up tasks
// unboundedly and exhausting memory.
func New[T any](n, queueSize int, handler Handler[T], log *slog.Logger) *Pool[T] {
	if log == nil {
		log = slog.Default()
	}
	p := &Pool[T]{
		jobs:    make(chan T, queueSize),
		handler: handler,
		log:     log,
	}
	p.wg.Add(n)
	for i := 0; i < n; i++ {
		go p.runWorker(context.Background(), i)
	}
	return p
}

func (p *Pool[T]) runWorker(ctx context.Context, id int) {
	defer p.wg.Done()
	for job := range p.jobs {
		if err := p.handler(ctx, job); err != nil {
			p.log.Error("worker job failed", "worker_id", id, "error", err)
		}
	}
}

// Submit enqueues a job. If ctx is canceled, it gives up waiting to
// enqueue and returns ctx.Err(), avoiding a situation where the request
// has already timed out but the job is still stuck behind a full queue.
func (p *Pool[T]) Submit(ctx context.Context, job T) error {
	select {
	case p.jobs <- job:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Shutdown closes the task queue and waits for all running workers to
// finish their current job before returning. Typical usage: call this
// after receiving SIGTERM to implement graceful shutdown.
func (p *Pool[T]) Shutdown() {
	close(p.jobs)
	p.wg.Wait()
}
