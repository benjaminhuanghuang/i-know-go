// Command api is the entry point for the flash-sale service: it wires up
// inventory, rate limiting, the worker pool, and the HTTP server, and
// handles graceful shutdown.
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/benjaminhuanghuang/i-know-go/internal/httpserver"
	"github.com/benjaminhuanghuang/i-know-go/internal/inventory"
	"github.com/benjaminhuanghuang/i-know-go/internal/observability"
	"github.com/benjaminhuanghuang/i-know-go/internal/order"
	"github.com/benjaminhuanghuang/i-know-go/internal/ratelimit"
	"github.com/benjaminhuanghuang/i-know-go/internal/worker"
)

// config centralizes startup parameters, all overridable via environment
// variables, so stock/rate-limit thresholds can be tuned for load tests
// without recompiling.
type config struct {
	ListenAddr      string
	ItemID          string
	Stock           int64
	RateLimitRPS    float64
	RateLimitBurst  int
	NotifyWorkers   int
	NotifyQueueSize int
	RedisAddr       string // non-empty uses RedisStore for multi-instance deployments; otherwise single-instance MemoryStore.
}

func loadConfig() config {
	return config{
		ListenAddr:      getEnv("LISTEN_ADDR", ":8080"),
		ItemID:          getEnv("ITEM_ID", "sku-1"),
		Stock:           getEnvInt64("STOCK", 100),
		RateLimitRPS:    float64(getEnvInt64("RATE_LIMIT_RPS", 50)),
		RateLimitBurst:  int(getEnvInt64("RATE_LIMIT_BURST", 100)),
		NotifyWorkers:   int(getEnvInt64("NOTIFY_WORKERS", 8)),
		NotifyQueueSize: int(getEnvInt64("NOTIFY_QUEUE_SIZE", 1024)),
		RedisAddr:       getEnv("REDIS_ADDR", ""),
	}
}

// newStore picks the inventory backend based on config: with no Redis
// configured it uses the single-instance in-memory implementation, so
// local demos/unit tests don't depend on an external service; set
// REDIS_ADDR when deploying multiple instances to switch to RedisStore,
// which uses a Lua script to guarantee atomic cross-instance decrements.
func newStore(ctx context.Context, cfg config, log *slog.Logger) inventory.Store {
	if cfg.RedisAddr == "" {
		log.Info("using in-memory inventory store (single instance only)")
		return inventory.NewMemoryStore(map[string]int64{cfg.ItemID: cfg.Stock})
	}

	client := redis.NewClient(&redis.Options{Addr: cfg.RedisAddr})
	store := inventory.NewRedisStore(client)
	if err := store.Seed(ctx, cfg.ItemID, cfg.Stock); err != nil {
		log.Error("failed to seed redis inventory", "error", err)
		os.Exit(1)
	}
	log.Info("using redis inventory store", "addr", cfg.RedisAddr)
	return store
}

func main() {
	cfg := loadConfig()
	log := observability.NewLogger()
	metrics := observability.NewMetrics()

	store := newStore(context.Background(), cfg, log)

	notifyPool := worker.New(cfg.NotifyWorkers, cfg.NotifyQueueSize, func(ctx context.Context, o order.Order) error {
		// Placeholder "slow operation": a real-world version would send
		// an SMS, write an audit record, or call a downstream service.
		log.InfoContext(ctx, "order notification sent", "order_id", o.ID, "item_id", o.ItemID)
		return nil
	}, log)

	orderSvc := order.New(store, notifyPool, log)
	limiter := ratelimit.New(cfg.RateLimitRPS, cfg.RateLimitBurst)

	server := httpserver.New(cfg.ListenAddr, orderSvc, limiter, metrics, log)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	log.Info("server starting", "addr", cfg.ListenAddr, "item", cfg.ItemID, "stock", cfg.Stock)
	if err := server.Run(ctx); err != nil {
		log.Error("server stopped with error", "error", err)
		os.Exit(1)
	}

	log.Info("draining async worker pool before exit")
	shutdownNotifyPool(notifyPool)
	log.Info("server stopped cleanly")
}

// shutdownNotifyPool gives queued notification jobs a timeout window to
// finish, so the shutdown flow doesn't wait forever if a job gets stuck.
func shutdownNotifyPool(pool *worker.Pool[order.Order]) {
	done := make(chan struct{})
	go func() {
		pool.Shutdown()
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(10 * time.Second):
		slog.Warn("worker pool shutdown timed out, exiting anyway")
	}
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func getEnvInt64(key string, fallback int64) int64 {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return fallback
	}
	return n
}
