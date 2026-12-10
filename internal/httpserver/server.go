// Package httpserver wires up the HTTP layer: routing, middleware chain,
// and graceful shutdown.
//
// Routing uses the method + path pattern matching natively supported by
// net/http since Go 1.22 ("POST /items/{id}/orders"), so no third-party
// router is needed.
package httpserver

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/benjaminhuanghuang/i-know-go/internal/inventory"
	"github.com/benjaminhuanghuang/i-know-go/internal/observability"
	"github.com/benjaminhuanghuang/i-know-go/internal/order"
	"github.com/benjaminhuanghuang/i-know-go/internal/ratelimit"
)

type Server struct {
	httpServer *http.Server
}

// New assembles the full route + middleware chain.
func New(addr string, orders *order.Service, limiter *ratelimit.PerIPLimiter, metrics *observability.Metrics, log *slog.Logger) *Server {
	mux := http.NewServeMux()

	mux.HandleFunc("POST /items/{id}/orders", metrics.InstrumentRoute("place_order", placeOrderHandler(orders, metrics, log)))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.Handle("GET /metrics", metrics.Handler())

	// Middleware order: rate limiting is outermost, to drop excess
	// requests as early as possible; logging comes next, so even
	// rate-limited requests still get an access log entry.
	var handler http.Handler = mux
	handler = limiter.Middleware(handler)

	return &Server{
		httpServer: &http.Server{
			Addr:              addr,
			Handler:           handler,
			ReadHeaderTimeout: 5 * time.Second,
		},
	}
}

func placeOrderHandler(svc *order.Service, metrics *observability.Metrics, log *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		itemID := r.PathValue("id")
		idempotencyKey := r.Header.Get("Idempotency-Key")
		if idempotencyKey == "" {
			http.Error(w, "missing Idempotency-Key header", http.StatusBadRequest)
			return
		}

		o, err := svc.PlaceOrder(r.Context(), itemID, idempotencyKey)
		switch {
		case err == nil:
			metrics.ObserveOrderResult("ok")
			writeJSON(w, http.StatusCreated, o)
		case errors.Is(err, inventory.ErrOutOfStock):
			metrics.ObserveOrderResult("out_of_stock")
			http.Error(w, "out of stock", http.StatusConflict)
		default:
			metrics.ObserveOrderResult("error")
			log.ErrorContext(r.Context(), "place order failed", "error", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
		}
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// Run starts the server and blocks until ctx is canceled (typically
// triggered by signal.NotifyContext), then performs a graceful shutdown:
// stop accepting new connections and give in-flight requests a timeout
// window to finish.
func (s *Server) Run(ctx context.Context) error {
	errCh := make(chan error, 1)
	go func() {
		if err := s.httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return s.httpServer.Shutdown(shutdownCtx)
	}
}
