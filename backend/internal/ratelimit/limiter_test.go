package ratelimit

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/travail/vellichor/backend/internal/httpmw"
)

func TestLimiter_AllowAndRefill(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	l := New(2, time.Minute)
	l.now = func() time.Time { return now }

	if ok, _ := l.Allow("1.2.3.4"); !ok {
		t.Fatal("first request should be allowed")
	}
	if ok, _ := l.Allow("1.2.3.4"); !ok {
		t.Fatal("second request should be allowed")
	}
	ok, retryAfter := l.Allow("1.2.3.4")
	if ok {
		t.Fatal("third request should be rejected")
	}
	if retryAfter <= 0 {
		t.Errorf("retryAfter = %v, want > 0", retryAfter)
	}

	// Advance time to refill one token.
	now = now.Add(30 * time.Second)
	if ok, _ := l.Allow("1.2.3.4"); !ok {
		t.Fatal("request after refill should be allowed")
	}
}

func TestLimiter_MaxBucketsLRU(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	l := New(1, time.Minute, WithMaxBuckets(2))
	l.now = func() time.Time { return now }

	if ok, _ := l.Allow("k1"); !ok {
		t.Fatal("k1 should be allowed")
	}
	now = now.Add(time.Second)
	if ok, _ := l.Allow("k2"); !ok {
		t.Fatal("k2 should be allowed")
	}
	// Touch k1 so k2 becomes the least recently used entry.
	now = now.Add(time.Second)
	_, _ = l.Allow("k1")

	now = now.Add(time.Second)
	if ok, _ := l.Allow("k3"); !ok {
		t.Fatal("k3 should be allowed")
	}

	if got := len(l.buckets); got != 2 {
		t.Fatalf("len(buckets) = %d, want 2", got)
	}
	if _, ok := l.buckets["k2"]; ok {
		t.Error("expected k2 (LRU) to be evicted")
	}
	if _, ok := l.buckets["k1"]; !ok {
		t.Error("expected k1 to remain")
	}
	if _, ok := l.buckets["k3"]; !ok {
		t.Error("expected k3 to remain")
	}
	if l.order.Len() != len(l.buckets) {
		t.Errorf("order.Len() = %d, want %d", l.order.Len(), len(l.buckets))
	}

	// Verify Cleanup removes elements from both map and LRU list.
	now = now.Add(20 * time.Minute)
	l.Cleanup(10 * time.Minute)
	if len(l.buckets) != 0 || l.order.Len() != 0 {
		t.Errorf("after Cleanup: buckets=%d order=%d, want 0/0", len(l.buckets), l.order.Len())
	}
}

func TestWithMaxBuckets_IgnoresNonPositive(t *testing.T) {
	l := New(1, time.Minute, WithMaxBuckets(0))
	if l.maxBuckets != defaultMaxBuckets {
		t.Errorf("maxBuckets = %d, want %d", l.maxBuckets, defaultMaxBuckets)
	}
	l2 := New(1, time.Minute, WithMaxBuckets(-5))
	if l2.maxBuckets != defaultMaxBuckets {
		t.Errorf("maxBuckets = %d, want %d", l2.maxBuckets, defaultMaxBuckets)
	}
}

func TestClientIP(t *testing.T) {
	tests := []struct {
		name        string
		remoteAddr  string
		xffHeaders  []string
		trustProxy  bool
		trustedHops int
		want        string
	}{
		{
			name:        "trustProxy=false ignores X-Forwarded-For",
			remoteAddr:  "10.0.0.1:54321",
			xffHeaders:  []string{"203.0.113.7, 10.0.0.1"},
			trustProxy:  false,
			trustedHops: 1,
			want:        "10.0.0.1",
		},
		{
			name:        "single hop reads rightmost entry",
			remoteAddr:  "10.0.0.1:54321",
			xffHeaders:  []string{"198.51.100.99, 203.0.113.7"},
			trustProxy:  true,
			trustedHops: 1,
			want:        "203.0.113.7",
		},
		{
			name:        "two hops skips proxy entry and resists spoofed prefix",
			remoteAddr:  "10.0.0.1:54321",
			xffHeaders:  []string{"1.2.3.4, 203.0.113.7, 10.0.0.2"},
			trustProxy:  true,
			trustedHops: 2,
			want:        "203.0.113.7",
		},
		{
			name:        "multiple X-Forwarded-For header lines are flattened",
			remoteAddr:  "10.0.0.1:54321",
			xffHeaders:  []string{"1.2.3.4", "203.0.113.7, 10.0.0.2"},
			trustProxy:  true,
			trustedHops: 2,
			want:        "203.0.113.7",
		},
		{
			name:        "invalid IP entries are ignored",
			remoteAddr:  "10.0.0.1:54321",
			xffHeaders:  []string{"203.0.113.7, not-an-ip, 10.0.0.2"},
			trustProxy:  true,
			trustedHops: 2,
			want:        "203.0.113.7",
		},
		{
			name:        "insufficient entries falls back to RemoteAddr",
			remoteAddr:  "10.0.0.1:54321",
			xffHeaders:  []string{"203.0.113.7"},
			trustProxy:  true,
			trustedHops: 2,
			want:        "10.0.0.1",
		},
		{
			name:        "empty X-Forwarded-For falls back to RemoteAddr",
			remoteAddr:  "10.0.0.1:54321",
			xffHeaders:  nil,
			trustProxy:  true,
			trustedHops: 1,
			want:        "10.0.0.1",
		},
		{
			name:        "non-positive hops defaults to 1",
			remoteAddr:  "10.0.0.1:54321",
			xffHeaders:  []string{"1.2.3.4, 203.0.113.7"},
			trustProxy:  true,
			trustedHops: 0,
			want:        "203.0.113.7",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/signin", nil)
			req.RemoteAddr = tt.remoteAddr
			for _, v := range tt.xffHeaders {
				req.Header.Add("X-Forwarded-For", v)
			}
			if got := ClientIP(req, tt.trustProxy, tt.trustedHops); got != tt.want {
				t.Errorf("ClientIP() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestMiddleware_429Response(t *testing.T) {
	l := New(1, time.Minute)
	var rejected int
	h := Middleware([]Rule{
		{Method: http.MethodPost, Path: "/api/signin", Limiter: l, OnReject: func() { rejected++ }},
	}, false, 1, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req1 := httptest.NewRequest(http.MethodPost, "/api/signin", nil)
	req1.RemoteAddr = "127.0.0.1:1111"
	rec1 := httptest.NewRecorder()
	h.ServeHTTP(rec1, req1)
	if rec1.Code != http.StatusOK {
		t.Fatalf("first status = %d, want 200", rec1.Code)
	}

	req2 := httptest.NewRequest(http.MethodPost, "/api/signin", nil)
	req2 = req2.WithContext(httpmw.WithRequestID(req2.Context(), "req-rl-456"))
	req2.RemoteAddr = "127.0.0.1:2222"
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusTooManyRequests {
		t.Fatalf("second status = %d, want 429", rec2.Code)
	}
	if rejected != 1 {
		t.Errorf("rejected = %d, want 1", rejected)
	}
	if ct := rec2.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
		t.Errorf("Content-Type = %q, want application/json; charset=utf-8", ct)
	}
	if ra := rec2.Header().Get("Retry-After"); ra == "" {
		t.Error("Retry-After header is empty")
	}
	var body httpmw.ErrorResponse
	if err := json.NewDecoder(rec2.Body).Decode(&body); err != nil {
		t.Fatalf("failed to decode body: %v", err)
	}
	if body.Message != "too many requests" {
		t.Errorf("message = %q, want %q", body.Message, "too many requests")
	}
	if body.Code != "rate_limited" {
		t.Errorf("code = %q, want %q", body.Code, "rate_limited")
	}
	if body.RequestID != "req-rl-456" {
		t.Errorf("requestId = %q, want %q", body.RequestID, "req-rl-456")
	}
}
