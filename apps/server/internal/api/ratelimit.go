package api

import (
	"math"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// bucket is one token bucket.
type bucket struct {
	tokens float64
	last   time.Time
}

// RateLimiter is an in-process token-bucket limiter keyed by string (IP or
// user id). Sufficient for the single-binary deployment target; per-instance
// state matches the SQLite-first architecture.
type RateLimiter struct {
	mu      sync.Mutex
	buckets map[string]*bucket
	rate    float64 // tokens per second
	burst   int
}

// NewRateLimiter builds a limiter allowing `perMinute` requests per key with
// an immediate burst of the same size.
func NewRateLimiter(perMinute int) *RateLimiter {
	l := &RateLimiter{
		buckets: map[string]*bucket{},
		rate:    float64(perMinute) / 60.0,
		burst:   perMinute,
	}
	go l.sweep()
	return l
}

// Allow consumes one token for key, reporting the wait in seconds when
// exhausted.
func (l *RateLimiter) Allow(key string) (bool, int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	b, ok := l.buckets[key]
	if !ok {
		l.buckets[key] = &bucket{tokens: float64(l.burst) - 1, last: now}
		return true, 0
	}
	b.tokens += now.Sub(b.last).Seconds() * l.rate
	b.last = now
	if b.tokens > float64(l.burst) {
		b.tokens = float64(l.burst)
	}
	if b.tokens < 1 {
		wait := (1 - b.tokens) / l.rate
		return false, int(math.Ceil(wait))
	}
	b.tokens--
	return true, 0
}

// sweep removes idle buckets to bound memory.
func (l *RateLimiter) sweep() {
	for range time.Tick(5 * time.Minute) {
		l.mu.Lock()
		cutoff := time.Now().Add(-10 * time.Minute)
		for k, b := range l.buckets {
			if b.last.Before(cutoff) {
				delete(l.buckets, k)
			}
		}
		l.mu.Unlock()
	}
}

// Middleware rejects with 429 + Retry-After when the key exceeds its budget.
func (l *RateLimiter) Middleware(key func(r *http.Request) string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if ok, retry := l.Allow(key(r)); !ok {
				w.Header().Set("Retry-After", strconv.Itoa(retry))
				w.Header().Set("Content-Type", "application/json; charset=utf-8")
				w.WriteHeader(http.StatusTooManyRequests)
				_, _ = w.Write([]byte(`{"error":{"code":"RATE_LIMITED","message":"操作过于频繁，请稍后再试。","request_id":"` +
					RequestID(r.Context()) + `"}}`))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
