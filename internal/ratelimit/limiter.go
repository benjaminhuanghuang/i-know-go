// Package ratelimit provides a per-IP token-bucket rate-limiting
// middleware, used to drop excess flash-sale traffic before it reaches
// the worker pool / DB.
package ratelimit

import (
	"net"
	"net/http"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

// PerIPLimiter maintains an independent token bucket per source IP.
// Limiter instances are stored in a sync.Map: reads dominate writes (the
// same IP revisiting only reads, never writes), which fits sync.Map
// better than a Mutex+map in this scenario.
type PerIPLimiter struct {
	limiters sync.Map // ip -> *entry
	rps      float64
	burst    int

	// idleTTL-expired limiters get cleaned up in the background so the
	// map doesn't grow unbounded over a long-running process.
	idleTTL time.Duration
}

type entry struct {
	limiter  *rate.Limiter
	lastSeen time.Time
	mu       sync.Mutex
}

// New creates a limiter allowing rps requests per second per IP, with
// burst allowed bursts.
func New(rps float64, burst int) *PerIPLimiter {
	l := &PerIPLimiter{rps: rps, burst: burst, idleTTL: 10 * time.Minute}
	go l.gcLoop()
	return l
}

func (l *PerIPLimiter) get(ip string) *entry {
	if v, ok := l.limiters.Load(ip); ok {
		e := v.(*entry)
		e.mu.Lock()
		e.lastSeen = time.Now()
		e.mu.Unlock()
		return e
	}
	e := &entry{limiter: rate.NewLimiter(rate.Limit(l.rps), l.burst), lastSeen: time.Now()}
	actual, _ := l.limiters.LoadOrStore(ip, e)
	return actual.(*entry)
}

func (l *PerIPLimiter) gcLoop() {
	ticker := time.NewTicker(l.idleTTL)
	defer ticker.Stop()
	for range ticker.C {
		l.limiters.Range(func(key, value any) bool {
			e := value.(*entry)
			e.mu.Lock()
			idle := time.Since(e.lastSeen) > l.idleTTL
			e.mu.Unlock()
			if idle {
				l.limiters.Delete(key)
			}
			return true
		})
	}
}

// Middleware wraps an http.Handler, returning 429 when the rate limit is
// exceeded.
func (l *PerIPLimiter) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := clientIP(r)
		if !l.get(ip).limiter.Allow() {
			w.Header().Set("Retry-After", "1")
			http.Error(w, "too many requests", http.StatusTooManyRequests)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func clientIP(r *http.Request) string {
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return host
	}
	return r.RemoteAddr
}
