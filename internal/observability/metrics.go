// Package observability centralizes logging and metrics so they can be
// wired up in one place in main; business code (order/inventory/worker)
// doesn't depend on Prometheus directly.
package observability

import (
	"net/http"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// Metrics aggregates the handful of core metrics this service cares
// about: QPS, latency distribution, and order outcome breakdown. In a
// flash-sale scenario these three metrics basically answer "can the
// system handle the current load".
type Metrics struct {
	requestsTotal   *prometheus.CounterVec
	requestDuration *prometheus.HistogramVec
	orderResults    *prometheus.CounterVec
}

func NewMetrics() *Metrics {
	return &Metrics{
		requestsTotal: promauto.NewCounterVec(prometheus.CounterOpts{
			Name: "http_requests_total",
			Help: "Total HTTP requests by route and status code.",
		}, []string{"route", "status"}),
		requestDuration: promauto.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "http_request_duration_seconds",
			Help:    "HTTP request latency by route.",
			Buckets: prometheus.DefBuckets,
		}, []string{"route"}),
		orderResults: promauto.NewCounterVec(prometheus.CounterOpts{
			Name: "flashsale_order_results_total",
			Help: "Order outcomes: ok, out_of_stock, error.",
		}, []string{"result"}),
	}
}

// Handler exposes the standard /metrics endpoint for Prometheus to scrape.
func (m *Metrics) Handler() http.Handler {
	return promhttp.Handler()
}

// ObserveOrderResult records one order outcome; called by the order
// handler.
func (m *Metrics) ObserveOrderResult(result string) {
	m.orderResults.WithLabelValues(result).Inc()
}

// InstrumentRoute wraps a handler, recording request count and latency
// distribution. route is the caller-supplied logical route name (rather
// than the actual path), avoiding blowing up metric cardinality with
// paths that contain IDs.
func (m *Metrics) InstrumentRoute(route string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next(sw, r)
		m.requestDuration.WithLabelValues(route).Observe(time.Since(start).Seconds())
		m.requestsTotal.WithLabelValues(route, statusClass(sw.status)).Inc()
	}
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func statusClass(code int) string {
	switch {
	case code >= 500:
		return "5xx"
	case code >= 400:
		return "4xx"
	default:
		return "2xx"
	}
}
