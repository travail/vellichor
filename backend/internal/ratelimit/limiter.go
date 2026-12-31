// Package ratelimit provides an in-memory per-IP token-bucket rate limiter
// middleware using only the standard library.
package ratelimit

import (
	"context"
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/travail/vellichor/backend/internal/httpmw"
)

type bucket struct {
	tokens   float64
	lastSeen time.Time
}

// Limiter tracks per-key token buckets in memory.
type Limiter struct {
	mu       sync.Mutex
	buckets  map[string]*bucket
	rate     float64 // tokens per second
	capacity float64 // max burst
	now      func() time.Time
}

// New returns a Limiter that allows burst requests immediately and refills at
// limit requests per window.
func New(limit int, window time.Duration) *Limiter {
	if limit <= 0 {
		limit = 1
	}
	if window <= 0 {
		window = time.Minute
	}
	return &Limiter{
		buckets:  make(map[string]*bucket),
		rate:     float64(limit) / window.Seconds(),
		capacity: float64(limit),
		now:      time.Now,
	}
}

// Allow consumes one token for key if available. When denied, retryAfter is
// the duration until the next token becomes available.
func (l *Limiter) Allow(key string) (allowed bool, retryAfter time.Duration) {
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()

	b, ok := l.buckets[key]
	if !ok {
		l.buckets[key] = &bucket{tokens: l.capacity - 1, lastSeen: now}
		return true, 0
	}

	elapsed := now.Sub(b.lastSeen).Seconds()
	if elapsed > 0 {
		b.tokens = math.Min(l.capacity, b.tokens+elapsed*l.rate)
		b.lastSeen = now
	}
	if b.tokens >= 1 {
		b.tokens -= 1
		return true, 0
	}
	missing := 1 - b.tokens
	waitSec := missing / l.rate
	return false, time.Duration(math.Ceil(waitSec) * float64(time.Second))
}

// Cleanup removes buckets that have been idle longer than maxIdle.
func (l *Limiter) Cleanup(maxIdle time.Duration) {
	cutoff := l.now().Add(-maxIdle)
	l.mu.Lock()
	defer l.mu.Unlock()
	for k, b := range l.buckets {
		if b.lastSeen.Before(cutoff) {
			delete(l.buckets, k)
		}
	}
}

// RunCleanup periodically calls Cleanup until ctx is cancelled.
func (l *Limiter) RunCleanup(ctx context.Context, interval, maxIdle time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			l.Cleanup(maxIdle)
		}
	}
}

// ClientIP extracts the client IP from r. By default it returns the host part
// of r.RemoteAddr. Only when trustProxy is true does it inspect the first
// entry of X-Forwarded-For, falling back to r.RemoteAddr if empty.
func ClientIP(r *http.Request, trustProxy bool) string {
	if trustProxy {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			first, _, _ := strings.Cut(xff, ",")
			if ip := strings.TrimSpace(first); ip != "" {
				return ip
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil && host != "" {
		return host
	}
	return r.RemoteAddr
}

// WriteTooManyRequests writes a 429 JSON response with Retry-After set to at
// least 1 second using the unified error schema.
func WriteTooManyRequests(ctx context.Context, w http.ResponseWriter, retryAfter time.Duration) {
	secs := int(math.Ceil(retryAfter.Seconds()))
	if secs < 1 {
		secs = 1
	}
	w.Header().Set("Retry-After", strconv.Itoa(secs))
	httpmw.WriteError(ctx, w, http.StatusTooManyRequests, "rate_limited", "too many requests")
}

// Rule describes a single endpoint rate limit rule.
type Rule struct {
	Method  string
	Path    string // exact match unless Prefix is true
	Prefix  bool
	Limiter *Limiter
}

// Middleware wraps next and enforces rules in order on matching requests.
func Middleware(rules []Rule, trustProxy bool, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, rule := range rules {
			if rule.Method != "" && r.Method != rule.Method {
				continue
			}
			matched := r.URL.Path == rule.Path
			if rule.Prefix {
				matched = strings.HasPrefix(r.URL.Path, rule.Path)
			}
			if !matched {
				continue
			}
			ip := ClientIP(r, trustProxy)
			if allowed, retryAfter := rule.Limiter.Allow(ip); !allowed {
				WriteTooManyRequests(r.Context(), w, retryAfter)
				return
			}
			break
		}
		next.ServeHTTP(w, r)
	})
}
