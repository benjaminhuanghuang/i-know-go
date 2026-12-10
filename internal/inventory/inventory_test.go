package inventory

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
)

// TestMemoryStore_NoOversell is the single most important test in this
// project: stock of 100, 1000 goroutines competing for it concurrently,
// asserting that the number of successes equals exactly 100 — neither
// oversold nor undersold. Running it with -race also verifies there's no
// data race.
func TestMemoryStore_NoOversell(t *testing.T) {
	const (
		stock      = 100
		concurrent = 1000
	)
	store := NewMemoryStore(map[string]int64{"sku-1": stock})

	var (
		wg      sync.WaitGroup
		succeed atomic.Int64
	)
	wg.Add(concurrent)
	for i := 0; i < concurrent; i++ {
		go func() {
			defer wg.Done()
			if _, err := store.Decrement(context.Background(), "sku-1", 1); err == nil {
				succeed.Add(1)
			}
		}()
	}
	wg.Wait()

	if got := succeed.Load(); got != stock {
		t.Fatalf("succeed orders = %d, want %d", got, stock)
	}
	remaining, err := store.Stock(context.Background(), "sku-1")
	if err != nil {
		t.Fatalf("Stock() error = %v", err)
	}
	if remaining != 0 {
		t.Fatalf("remaining stock = %d, want 0", remaining)
	}
}
