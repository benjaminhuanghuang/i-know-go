package observability

import (
	"context"
	"log/slog"
	"net/http"
	"os"
)

// NewLogger returns a JSON-emitting structured logger, suitable for
// ingestion and parsing by log platforms.
func NewLogger() *slog.Logger {
	return slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}))
}

type requestIDKey struct{}

// WithRequestID stores a request id in the context so logs and
// downstream calls can all carry it, making it easy to trace a single
// request through logs under heavy concurrent traffic.
func WithRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, requestIDKey{}, id)
}

func RequestIDFrom(ctx context.Context) string {
	if id, ok := ctx.Value(requestIDKey{}).(string); ok {
		return id
	}
	return ""
}

// LoggingMiddleware generates or forwards a request id for each request,
// and records a basic access log entry.
func LoggingMiddleware(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			reqID := r.Header.Get("X-Request-ID")
			if reqID == "" {
				reqID = randomID()
			}
			ctx := WithRequestID(r.Context(), reqID)
			w.Header().Set("X-Request-ID", reqID)

			log.InfoContext(ctx, "request received",
				"method", r.Method, "path", r.URL.Path, "request_id", reqID)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}
