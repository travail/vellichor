// Package ratelimit provides an in-memory per-IP token-bucket rate limiter
// middleware.
package ratelimit

import (
	"container/list"
	"context"
	"math"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/travail/vellichor/backend/internal/httpmw"
)

const defaultMaxBuckets = 10000

// Option configures a Limiter.
type Option func(*Limiter)

// WithMaxBuckets sets the maximum number of tracked keys in a Limiter.
// Values <= 0 keep the default (10000).
func WithMaxBuckets(n int) Option {
	return func(l *Limiter) {
		if n > 0 {
			l.maxBuckets = n
		}
	}
}

type bucket struct {
	key      string
	tokens   float64
	lastSeen time.Time
	elem     *list.Element
}

// Limiter tracks per-key token buckets in memory with an LRU capacity cap.
type Limiter struct {
	mu         sync.Mutex
	buckets    map[string]*bucket
	order      *list.List // front = most recently used, back = least recently used
	maxBuckets int
	rate       float64 // tokens per second
	capacity   float64 // max burst
	now        func() time.Time
}

// New returns a Limiter that allows burst requests immediately and refills at
// limit requests per window.
func New(limit int, window time.Duration, opts ...Option) *Limiter {
	if limit <= 0 {
		limit = 1
	}
	if window <= 0 {
		window = time.Minute
	}
	l := &Limiter{
		buckets:    make(map[string]*bucket),
		order:      list.New(),
		maxBuckets: defaultMaxBuckets,
		rate:       float64(limit) / window.Seconds(),
		capacity:   float64(limit),
		now:        time.Now,
	}
	for _, opt := range opts {
		opt(l)
	}
	return l
}

// Allow consumes one token for key if available. When denied, retryAfter is
// the duration until the next token becomes available.
func (l *Limiter) Allow(key string) (allowed bool, retryAfter time.Duration) {
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()

	b, ok := l.buckets[key]
	if !ok {
		for len(l.buckets) >= l.maxBuckets {
			oldest := l.order.Back()
			if oldest == nil {
				break
			}
			l.order.Remove(oldest)
			delete(l.buckets, oldest.Value.(*bucket).key)
		}
		b = &bucket{key: key, tokens: l.capacity - 1, lastSeen: now}
		b.elem = l.order.PushFront(b)
		l.buckets[key] = b
		return true, 0
	}

	l.order.MoveToFront(b.elem)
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
			l.order.Remove(b.elem)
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
// of r.RemoteAddr. When trustProxy is true, it parses valid IP addresses from
// all X-Forwarded-For headers and selects the entry trustedHops from the right.
// Values <= 0 for trustedHops default to 1. If X-Forwarded-For is empty or
// contains fewer than trustedHops valid entries, it falls back to r.RemoteAddr.
func ClientIP(r *http.Request, trustProxy bool, trustedHops int) string {
	if trustProxy {
		if trustedHops <= 0 {
			trustedHops = 1
		}
		var ips []string
		for _, header := range r.Header.Values("X-Forwarded-For") {
			for _, part := range strings.Split(header, ",") {
				candidate := strings.TrimSpace(part)
				if addr, err := netip.ParseAddr(candidate); err == nil {
					ips = append(ips, addr.String())
				}
			}
		}
		if len(ips) >= trustedHops {
			return ips[len(ips)-trustedHops]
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
	Method   string
	Path     string // exact match unless Prefix is true
	Prefix   bool
	Limiter  *Limiter
	OnReject func() // optional thread-safe callback invoked when a request is rejected
}

// Middleware wraps next and enforces rules in order on matching requests.
func Middleware(rules []Rule, trustProxy bool, trustedHops int, next http.Handler) http.Handler {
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
			ip := ClientIP(r, trustProxy, trustedHops)
			if allowed, retryAfter := rule.Limiter.Allow(ip); !allowed {
				if rule.OnReject != nil {
					rule.OnReject()
				}
				WriteTooManyRequests(r.Context(), w, retryAfter)
				return
			}
			break
		}
		next.ServeHTTP(w, r)
	})
}
