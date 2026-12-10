// Package inventory provides stock decrement for a flash-sale scenario.
//
// Core constraint: under high concurrency we must never oversell, and we
// shouldn't lock up stock so hard that we undersell either.
// Two implementations are provided:
//   - MemoryStore: single-instance scenario, uses a CAS loop for lock-free
//     decrements, suitable for unit tests / local demos.
//   - RedisStore: multi-instance deployment scenario, uses a Lua script to
//     make "read stock + check + decrement" a single atomic Redis
//     operation, which naturally solves the cross-process race.
//
// Both implement the same Store interface, so order.Service doesn't care
// which backend is behind it.
package inventory

import (
	"context"
	"errors"
	"sync/atomic"
)

// ErrOutOfStock indicates insufficient stock; callers should treat this as
// a failed order (not something to retry).
var ErrOutOfStock = errors.New("inventory: out of stock")

// Store is the abstraction for stock decrement; implementations must
// guarantee Decrement is atomic under concurrent calls.
type Store interface {
	// Decrement atomically subtracts n from itemID's stock.
	// Returns ErrOutOfStock if stock is insufficient, leaving the stock
	// unchanged (it will never go negative).
	Decrement(ctx context.Context, itemID string, n int64) (remaining int64, err error)
	// Stock returns the current stock level, for display/debugging only;
	// it does not guarantee strong consistency (the Redis implementation
	// may be affected by network latency).
	Stock(ctx context.Context, itemID string) (int64, error)
}

// MemoryStore is a single-instance stock implementation based on atomic
// CAS.
//
// Why CAS instead of a Mutex: decrementing stock is a short
// read-compare-write critical section, and atomic.Int64.CompareAndSwap
// avoids the context-switch overhead of a lock under high contention —
// just spin and retry on failure. This is the idiomatic Go approach for
// this kind of counter contention.
type MemoryStore struct {
	stocks map[string]*atomic.Int64
}

// NewMemoryStore creates an in-memory inventory; initial holds the
// starting stock for each item.
func NewMemoryStore(initial map[string]int64) *MemoryStore {
	s := &MemoryStore{stocks: make(map[string]*atomic.Int64, len(initial))}
	for id, qty := range initial {
		v := &atomic.Int64{}
		v.Store(qty)
		s.stocks[id] = v
	}
	return s
}

func (s *MemoryStore) Decrement(_ context.Context, itemID string, n int64) (int64, error) {
	v, ok := s.stocks[itemID]
	if !ok {
		return 0, ErrOutOfStock
	}
	for {
		cur := v.Load()
		if cur < n {
			return cur, ErrOutOfStock
		}
		next := cur - n
		if v.CompareAndSwap(cur, next) {
			return next, nil
		}
		// CAS failed, meaning another goroutine updated the stock first;
		// reload and retry.
	}
}

func (s *MemoryStore) Stock(_ context.Context, itemID string) (int64, error) {
	v, ok := s.stocks[itemID]
	if !ok {
		return 0, ErrOutOfStock
	}
	return v.Load(), nil
}
