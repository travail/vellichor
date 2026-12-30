package httpmw

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"log/slog"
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
