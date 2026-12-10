package order

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/benjaminhuanghuang/i-know-go/internal/inventory"
)

type syncSubmitter struct {
	calls atomic.Int64
}

func (s *syncSubmitter) Submit(_ context.Context, _ Order) error {
	s.calls.Add(1)
	return nil
}

func TestService_PlaceOrder_DuplicateIdempotencyKeyOnlyDecrementsOnce(t *testing.T) {
	store := inventory.NewMemoryStore(map[string]int64{"sku-1": 10})
	sub := &syncSubmitter{}
	svc := New(store, sub, nil)

	const concurrentRetries = 50
	var wg sync.WaitGroup
	wg.Add(concurrentRetries)
	for i := 0; i < concurrentRetries; i++ {
		go func() {
			defer wg.Done()
			// Same idempotency key retried concurrently, simulating a
			// client that resubmits due to a flaky network.
			if _, err := svc.PlaceOrder(context.Background(), "sku-1", "fixed-key"); err != nil {
				t.Errorf("PlaceOrder() error = %v", err)
			}
		}()
	}
	wg.Wait()

	remaining, err := store.Stock(context.Background(), "sku-1")
	if err != nil {
		t.Fatalf("Stock() error = %v", err)
	}
	if remaining != 9 {
		t.Fatalf("remaining stock = %d, want 9 (exactly one decrement across %d duplicate requests)", remaining, concurrentRetries)
	}
	if got := sub.calls.Load(); got != 1 {
		t.Fatalf("async notifications submitted = %d, want 1", got)
	}
}

func TestService_PlaceOrder_OutOfStock(t *testing.T) {
	store := inventory.NewMemoryStore(map[string]int64{"sku-1": 0})
	svc := New(store, &syncSubmitter{}, nil)

	if _, err := svc.PlaceOrder(context.Background(), "sku-1", "key-1"); err != ErrOutOfStock {
		t.Fatalf("PlaceOrder() error = %v, want ErrOutOfStock", err)
	}
}
