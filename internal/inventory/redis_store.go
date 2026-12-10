package inventory

import (
	"context"
	"errors"

	"github.com/redis/go-redis/v9"
)

// decrementScript packs "read stock + check + decrement" into a single
// atomic Redis operation via Lua, avoiding the race between GET and
// DECRBY (the classic check-then-act problem).
// KEYS[1] = stock key, ARGV[1] = quantity to decrement.
// Returns the remaining stock after decrement; returns -1 if stock is
// insufficient, which the caller translates into ErrOutOfStock.
const decrementScript = `
local stock = tonumber(redis.call('GET', KEYS[1]) or '-1')
if stock == nil or stock < tonumber(ARGV[1]) then
  return -1
end
return redis.call('DECRBY', KEYS[1], ARGV[1])
`

// RedisStore is a stock implementation for multi-instance deployments; it
// relies on Redis's single-threaded execution model to guarantee script
// atomicity, naturally solving cross-process/cross-machine contention.
type RedisStore struct {
	client *redis.Client
	script *redis.Script
	keyFn  func(itemID string) string
}

func NewRedisStore(client *redis.Client) *RedisStore {
	return &RedisStore{
		client: client,
		script: redis.NewScript(decrementScript),
		keyFn:  func(itemID string) string { return "inventory:stock:" + itemID },
	}
}

// Seed initializes an item's stock; call once at deployment/test setup.
func (s *RedisStore) Seed(ctx context.Context, itemID string, qty int64) error {
	return s.client.Set(ctx, s.keyFn(itemID), qty, 0).Err()
}

func (s *RedisStore) Decrement(ctx context.Context, itemID string, n int64) (int64, error) {
	res, err := s.script.Run(ctx, s.client, []string{s.keyFn(itemID)}, n).Int64()
	if err != nil {
		return 0, err
	}
	if res < 0 {
		return 0, ErrOutOfStock
	}
	return res, nil
}

func (s *RedisStore) Stock(ctx context.Context, itemID string) (int64, error) {
	v, err := s.client.Get(ctx, s.keyFn(itemID)).Int64()
	if errors.Is(err, redis.Nil) {
		return 0, ErrOutOfStock
	}
	return v, err
}
