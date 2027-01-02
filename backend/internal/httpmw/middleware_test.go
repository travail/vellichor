package httpmw

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRequestID(t *testing.T) {
	t.Run("generates UUID when header is missing", func(t *testing.T) {
		var gotCtxID string
		h := RequestID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotCtxID = RequestIDFromContext(r.Context())
			w.WriteHeader(http.StatusNoContent)
		}))

		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/test", nil))

		gotHeader := rec.Header().Get(RequestIDHeader)
		if gotHeader == "" || gotCtxID != gotHeader {
			t.Fatalf("header=%q ctx=%q, want matching non-empty ID", gotHeader, gotCtxID)
		}
	})

	t.Run("preserves valid incoming header", func(t *testing.T) {
		var gotCtxID string
		h := RequestID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotCtxID = RequestIDFromContext(r.Context())
			w.WriteHeader(http.StatusOK)
		}))

		req := httptest.NewRequest(http.MethodGet, "/test", nil)
		req.Header.Set(RequestIDHeader, "req-123_abc.456")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if got := rec.Header().Get(RequestIDHeader); got != "req-123_abc.456" || gotCtxID != got {
			t.Fatalf("header=%q ctx=%q, want req-123_abc.456", got, gotCtxID)
		}
	})

	t.Run("replaces invalid incoming header", func(t *testing.T) {
		invalid := "bad id\nwith newline"
		h := RequestID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		}))

		req := httptest.NewRequest(http.MethodGet, "/test", nil)
		req.Header.Set(RequestIDHeader, invalid)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		got := rec.Header().Get(RequestIDHeader)
		if got == "" || got == invalid {
			t.Fatalf("expected invalid header to be replaced, got %q", got)
		}
	})
}

func TestAccessLog(t *testing.T) {
	tests := []struct {
		name      string
		status    int
		wantLevel string
	}{
		{"200 logs INFO", http.StatusOK, "INFO"},
		{"404 logs WARN", http.StatusNotFound, "WARN"},
		{"500 logs ERROR", http.StatusInternalServerError, "ERROR"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			logger := slog.New(slog.NewJSONHandler(&buf, nil))

			h := RequestID(AccessLog(logger)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte("hello"))
			})))

			req := httptest.NewRequest(http.MethodGet, "/api/bookmarks?code=secret-oauth-code", nil)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			var entry map[string]any
			if err := json.Unmarshal(buf.Bytes(), &entry); err != nil {
				t.Fatalf("log line is not valid JSON: %v (%q)", err, buf.String())
			}
			if entry["level"] != tt.wantLevel {
				t.Errorf("level = %v, want %s", entry["level"], tt.wantLevel)
			}
			if entry["method"] != http.MethodGet {
				t.Errorf("method = %v, want GET", entry["method"])
			}
			if entry["path"] != "/api/bookmarks" {
				t.Errorf("path = %v, want /api/bookmarks", entry["path"])
			}
			if strings.Contains(buf.String(), "secret-oauth-code") {
				t.Errorf("query string leaked into access log: %s", buf.String())
			}
			if entry["status"] != float64(tt.status) {
				t.Errorf("status = %v, want %d", entry["status"], tt.status)
			}
			if entry["bytes"] != float64(5) {
				t.Errorf("bytes = %v, want 5", entry["bytes"])
			}
			if entry["request_id"] != rec.Header().Get(RequestIDHeader) {
				t.Errorf("request_id = %v, want %q", entry["request_id"], rec.Header().Get(RequestIDHeader))
			}
		})
	}
}

func TestSecurityHeaders(t *testing.T) {
	okHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	tests := []struct {
		name       string
		trustProxy bool
		tls        bool
		xfp        string
		wantHSTS   bool
	}{
		{"plain HTTP no HSTS", false, false, "", false},
		{"untrusted proxy ignores X-Forwarded-Proto", false, false, "https", false},
		{"direct TLS sets HSTS", false, true, "", true},
		{"trusted proxy lowercase https", true, false, "https", true},
		{"trusted proxy uppercase HTTPS", true, false, "HTTPS", true},
		{"trusted proxy multi-value https first", true, false, "https, http", true},
		{"trusted proxy http no HSTS", true, false, "http", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			if tt.tls {
				req.TLS = &tls.ConnectionState{}
			}
			if tt.xfp != "" {
				req.Header.Set("X-Forwarded-Proto", tt.xfp)
			}
			rec := httptest.NewRecorder()
			SecurityHeaders(tt.trustProxy)(okHandler).ServeHTTP(rec, req)

			if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
				t.Errorf("X-Content-Type-Options = %q, want nosniff", got)
			}
			if got := rec.Header().Get("X-Frame-Options"); got != "DENY" {
				t.Errorf("X-Frame-Options = %q, want DENY", got)
			}
			if got := rec.Header().Get("Referrer-Policy"); got != "strict-origin-when-cross-origin" {
				t.Errorf("Referrer-Policy = %q", got)
			}
			if got := rec.Header().Get("Permissions-Policy"); got != "camera=(), microphone=(), geolocation=()" {
				t.Errorf("Permissions-Policy = %q", got)
			}
			if got := rec.Header().Get("Content-Security-Policy"); got != defaultContentSecurityPolicy {
				t.Errorf("Content-Security-Policy = %q, want %q", got, defaultContentSecurityPolicy)
			}
			gotHSTS := rec.Header().Get("Strict-Transport-Security")
			if tt.wantHSTS && gotHSTS != "max-age=63072000; includeSubDomains" {
				t.Errorf("Strict-Transport-Security = %q, want max-age=63072000; includeSubDomains", gotHSTS)
			}
			if !tt.wantHSTS && gotHSTS != "" {
				t.Errorf("Strict-Transport-Security = %q, want empty", gotHSTS)
			}
		})
	}
}

func TestMaxBodyBytes(t *testing.T) {
	h := MaxBodyBytes(4)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, err := io.ReadAll(r.Body)
		if err != nil {
			NewErrorHandler()(r.Context(), w, r, err)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))

	recSmall := httptest.NewRecorder()
	h.ServeHTTP(recSmall, httptest.NewRequest(http.MethodPost, "/api/bookmarks", strings.NewReader("1234")))
	if recSmall.Code != http.StatusOK {
		t.Fatalf("small body status = %d, want 200", recSmall.Code)
	}

	recBig := httptest.NewRecorder()
	h.ServeHTTP(recBig, httptest.NewRequest(http.MethodPost, "/api/bookmarks", strings.NewReader("12345")))
	if recBig.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized body status = %d, want 413", recBig.Code)
	}
}

func TestRecover(t *testing.T) {
	t.Run("converts panic to 500 JSON and logs stack trace", func(t *testing.T) {
		var buf bytes.Buffer
		logger := slog.New(slog.NewJSONHandler(&buf, nil))

		h := RequestID(AccessLog(logger)(Recover(logger)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			panic("boom")
		}))))

		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/boom", nil))

		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("status = %d, want 500", rec.Code)
		}
		var resp ErrorResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("invalid JSON body: %v (%q)", err, rec.Body.String())
		}
		if resp.Code != "internal_error" || resp.Message != "internal server error" {
			t.Errorf("resp = %+v", resp)
		}
		if !strings.Contains(buf.String(), `"panic":"boom"`) {
			t.Errorf("expected panic log entry, got %s", buf.String())
		}
		if !strings.Contains(buf.String(), `"status":500`) {
			t.Errorf("expected access log with status 500, got %s", buf.String())
		}
	})

	t.Run("does not overwrite response when headers already written", func(t *testing.T) {
		var buf bytes.Buffer
		logger := slog.New(slog.NewJSONHandler(&buf, nil))

		h := Recover(logger)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte("partial"))
			panic("late boom")
		}))

		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/late", nil))

		if rec.Code != http.StatusAccepted {
			t.Fatalf("status = %d, want 202", rec.Code)
		}
		if rec.Body.String() != "partial" {
			t.Fatalf("body = %q, want partial", rec.Body.String())
		}
	})

	t.Run("re-panics http.ErrAbortHandler", func(t *testing.T) {
		h := Recover(slog.New(slog.NewTextHandler(io.Discard, nil)))(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			panic(http.ErrAbortHandler)
		}))

		defer func() {
			if rec := recover(); rec != http.ErrAbortHandler {
				t.Fatalf("recovered = %v, want http.ErrAbortHandler", rec)
			}
		}()
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/abort", nil))
	})
}

func TestSanitizeUserAgentAndRequestMetadata(t *testing.T) {
	if got := SanitizeUserAgent("Mozilla/5.0\x00\n\t(Test)"); got != "Mozilla/5.0(Test)" {
		t.Errorf("SanitizeUserAgent = %q, want %q", got, "Mozilla/5.0(Test)")
	}
	longUA := string(make([]rune, MaxUserAgentRunes+20))
	if got := SanitizeUserAgent(longUA); len(got) != 0 {
		// null runes are control chars and stripped
		t.Errorf("SanitizeUserAgent(nulls) = %q, want empty", got)
	}
	validLong := ""
	for i := 0; i < MaxUserAgentRunes+10; i++ {
		validLong += "あ"
	}
	if got := len([]rune(SanitizeUserAgent(validLong))); got != MaxUserAgentRunes {
		t.Errorf("SanitizeUserAgent rune len = %d, want %d", got, MaxUserAgentRunes)
	}

	var captured RequestMetadata
	h := RequestMetadataMiddleware(true, 1)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		captured = RequestMetadataFromContext(r.Context())
		w.WriteHeader(http.StatusOK)
	}))
	req := httptest.NewRequest(http.MethodGet, "/api/test", nil)
	req.RemoteAddr = "10.0.0.1:1234"
	req.Header.Set("X-Forwarded-For", "203.0.113.9")
	req.Header.Set("User-Agent", "TestAgent/1.0\r\n")
	h.ServeHTTP(httptest.NewRecorder(), req)

	if captured.IPAddress != "203.0.113.9" {
		t.Errorf("IPAddress = %q, want %q", captured.IPAddress, "203.0.113.9")
	}
	if captured.UserAgent != "TestAgent/1.0" {
		t.Errorf("UserAgent = %q, want %q", captured.UserAgent, "TestAgent/1.0")
	}
}
