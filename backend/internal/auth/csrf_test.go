package auth

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/travail/vellichor/backend/internal/httpmw"
)

func TestCSRFMiddleware(t *testing.T) {
	okHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	tests := []struct {
		name           string
		method         string
		headers        map[string]string
		allowedOrigins []string
		trustProxy     bool
		host           string
		wantCode       int
	}{
		{"GET bypasses CSRF", http.MethodGet, map[string]string{"Origin": "https://evil.example"}, nil, false, "localhost:5173", http.StatusOK},
		{"non-browser POST without origin headers", http.MethodPost, nil, nil, false, "localhost:5173", http.StatusOK},
		{"cross-site Sec-Fetch-Site rejected", http.MethodPost, map[string]string{"Sec-Fetch-Site": "cross-site"}, nil, false, "localhost:5173", http.StatusForbidden},
		{"Origin null rejected", http.MethodPost, map[string]string{"Origin": "null"}, nil, false, "localhost:5173", http.StatusForbidden},
		{"same-origin POST allowed", http.MethodPost, map[string]string{"Origin": "http://localhost:5173"}, nil, false, "localhost:5173", http.StatusOK},
		{"different port rejected", http.MethodPost, map[string]string{"Origin": "http://localhost:9999"}, nil, false, "localhost:5173", http.StatusForbidden},
		{"different scheme rejected", http.MethodPost, map[string]string{"Origin": "https://localhost:5173"}, nil, false, "localhost:5173", http.StatusForbidden},
		{"TRUST_PROXY honors X-Forwarded-Proto", http.MethodPost, map[string]string{"Origin": "https://app.example", "X-Forwarded-Proto": "https"}, nil, true, "app.example", http.StatusOK},
		{"allowedOrigins permits listed origin", http.MethodPost, map[string]string{"Origin": "https://app.example/"}, []string{"https://app.example"}, false, "internal:8080", http.StatusOK},
		{"allowedOrigins rejects unlisted origin", http.MethodPost, map[string]string{"Origin": "https://evil.example"}, []string{"https://app.example"}, false, "internal:8080", http.StatusForbidden},
		{"cross-site Referer rejected when Origin absent", http.MethodDelete, map[string]string{"Referer": "https://evil.example/page"}, nil, false, "localhost:5173", http.StatusForbidden},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, "http://"+tt.host+"/api/bookmarks", nil)
			req = req.WithContext(httpmw.WithRequestID(req.Context(), "req-csrf-123"))
			req.Host = tt.host
			for k, v := range tt.headers {
				req.Header.Set(k, v)
			}
			rec := httptest.NewRecorder()
			CSRFMiddleware(tt.allowedOrigins, tt.trustProxy, okHandler).ServeHTTP(rec, req)
			if rec.Code != tt.wantCode {
				t.Errorf("status = %d, want %d", rec.Code, tt.wantCode)
			}
			if tt.wantCode == http.StatusForbidden {
				if ct := rec.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
					t.Errorf("Content-Type = %q, want application/json; charset=utf-8", ct)
				}
				var body httpmw.ErrorResponse
				if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
					t.Fatalf("failed to decode body: %v", err)
				}
				if body.Message != "cross-site request forbidden" {
					t.Errorf("message = %q, want %q", body.Message, "cross-site request forbidden")
				}
				if body.Code != "csrf_forbidden" {
					t.Errorf("code = %q, want %q", body.Code, "csrf_forbidden")
				}
				if body.RequestID != "req-csrf-123" {
					t.Errorf("requestId = %q, want %q", body.RequestID, "req-csrf-123")
				}
			}
		})
	}
}
