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

func TestClientIP(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/signin", nil)
	req.RemoteAddr = "10.0.0.1:54321"
	req.Header.Set("X-Forwarded-For", "203.0.113.7, 10.0.0.1")

	if got := ClientIP(req, false); got != "10.0.0.1" {
		t.Errorf("ClientIP(trustProxy=false) = %q, want 10.0.0.1", got)
	}
	if got := ClientIP(req, true); got != "203.0.113.7" {
		t.Errorf("ClientIP(trustProxy=true) = %q, want 203.0.113.7", got)
	}
}

func TestMiddleware_429Response(t *testing.T) {
	l := New(1, time.Minute)
	h := Middleware([]Rule{
		{Method: http.MethodPost, Path: "/api/signin", Limiter: l},
	}, false, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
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
