package worker

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

func TestPool_ProcessesAllJobsAndShutsDownCleanly(t *testing.T) {
	var processed atomic.Int64

	pool := New(4, 16, func(_ context.Context, job int) error {
		processed.Add(int64(job))
		return nil
	}, nil)

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	const n = 100
	want := int64(0)
	for i := 1; i <= n; i++ {
		if err := pool.Submit(ctx, i); err != nil {
			t.Fatalf("Submit(%d) error = %v", i, err)
		}
		want += int64(i)
	}

	pool.Shutdown() // wait for all jobs to finish

	if got := processed.Load(); got != want {
		t.Fatalf("processed sum = %d, want %d", got, want)
	}
}

func TestPool_SubmitRespectsContextCancellation(t *testing.T) {
	block := make(chan struct{})
	pool := New(1, 0, func(_ context.Context, _ int) error {
		<-block // keep the worker busy to force the queue to back up
		return nil
	}, nil)
	// The worker is occupied by block; queueSize=0 means the next Submit
	// must wait for ctx to expire.
	_ = pool.Submit(context.Background(), 1)

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	err := pool.Submit(ctx, 2)

	// Unblock the worker before calling Shutdown — the order matters.
	// Shutdown waits for all workers to exit, and the worker can't
	// return from its handler until block is closed.
	close(block)
	pool.Shutdown()

	if err == nil {
		t.Fatal("Submit() error = nil, want context deadline exceeded")
	}
}
