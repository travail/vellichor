package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/travail/vellichor/backend/internal/httpmw"
)

// freePort asks the OS for an available TCP port on localhost.
func freePort(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("find free port: %v", err)
	}
	defer func() { _ = l.Close() }()
	return l.Addr().String()
}

func TestServeGracefulShutdown(t *testing.T) {
	addr := freePort(t)
	blockCh := make(chan struct{})
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-blockCh // holds the request open until shutdown is triggered
		w.WriteHeader(http.StatusOK)
	})

	ctx, cancel := context.WithCancel(context.Background())
	serveDone := make(chan error, 1)
	go func() {
		serveDone <- serve(ctx, addr, handler)
	}()

	waitForListener(t, addr)

	// Start an in-flight request, then cancel ctx to trigger shutdown while
	// the request is still being handled, proving Shutdown waits for it.
	reqDone := make(chan struct{})
	go func() {
		defer close(reqDone)
		resp, err := http.Get("http://" + addr)
		if err != nil {
			t.Errorf("GET during shutdown: %v", err)
			return
		}
		defer func() { _ = resp.Body.Close() }()
		if resp.StatusCode != http.StatusOK {
			t.Errorf("GET during shutdown status = %d, want %d", resp.StatusCode, http.StatusOK)
		}
	}()

	time.Sleep(50 * time.Millisecond) // let the request reach the handler
	cancel()
	close(blockCh) // unblock the in-flight handler so Shutdown can complete

	select {
	case <-reqDone:
	case <-time.After(2 * time.Second):
		t.Fatal("in-flight request did not complete before timeout")
	}

	select {
	case err := <-serveDone:
		if err != nil {
			t.Fatalf("serve() error = %v, want nil", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("serve() did not return before timeout")
	}
}

// waitForListener polls until addr accepts connections.
func waitForListener(t *testing.T, addr string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		conn, err := net.Dial("tcp", addr)
		if err == nil {
			_ = conn.Close()
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("server did not start listening on %s", addr)
}

func TestNewHTTPServerTimeouts(t *testing.T) {
	srv := newHTTPServer(":0", http.NotFoundHandler())
	if srv.ReadHeaderTimeout != readHeaderTimeout || srv.ReadHeaderTimeout <= 0 {
		t.Errorf("ReadHeaderTimeout = %v, want %v (> 0)", srv.ReadHeaderTimeout, readHeaderTimeout)
	}
	if srv.ReadTimeout != readTimeout || srv.ReadTimeout <= 0 {
		t.Errorf("ReadTimeout = %v, want %v (> 0)", srv.ReadTimeout, readTimeout)
	}
	if srv.WriteTimeout != writeTimeout || srv.WriteTimeout <= 0 {
		t.Errorf("WriteTimeout = %v, want %v (> 0)", srv.WriteTimeout, writeTimeout)
	}
	if srv.IdleTimeout != idleTimeout || srv.IdleTimeout <= 0 {
		t.Errorf("IdleTimeout = %v, want %v (> 0)", srv.IdleTimeout, idleTimeout)
	}
}

func TestValidateStaticDir(t *testing.T) {
	t.Run("valid directory with index.html", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html></html>"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := validateStaticDir(dir); err != nil {
			t.Errorf("validateStaticDir() error = %v, want nil", err)
		}
	})

	t.Run("missing directory", func(t *testing.T) {
		if err := validateStaticDir(filepath.Join(t.TempDir(), "missing")); err == nil {
			t.Error("validateStaticDir() error = nil, want error")
		}
	})

	t.Run("file instead of directory", func(t *testing.T) {
		f := filepath.Join(t.TempDir(), "file")
		if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := validateStaticDir(f); err == nil {
			t.Error("validateStaticDir() error = nil, want error")
		}
	})

	t.Run("missing index.html", func(t *testing.T) {
		if err := validateStaticDir(t.TempDir()); err == nil {
			t.Error("validateStaticDir() error = nil, want error")
		}
	})

	t.Run("index.html is a directory", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.Mkdir(filepath.Join(dir, "index.html"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := validateStaticDir(dir); err == nil {
			t.Error("validateStaticDir() error = nil, want error")
		}
	})
}

func TestNewRootHandler(t *testing.T) {
	apiHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("api:" + r.URL.Path))
	})
	staticFS := fstest.MapFS{
		"index.html":        {Data: []byte("<html>spa</html>")},
		"favicon.svg":       {Data: []byte("<svg/>")},
		"assets/app-123.js": {Data: []byte("console.log(1)")},
	}

	t.Run("API mounted under /api/ without staticFS", func(t *testing.T) {
		h := newRootHandler(apiHandler, nil, rootOptions{readyCheck: func(context.Context) error { return nil }})

		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/bookmarks", nil))
		if rec.Code != http.StatusOK || rec.Body.String() != "api:/bookmarks" {
			t.Errorf("GET /api/bookmarks = (%d, %q), want (200, api:/bookmarks)", rec.Code, rec.Body.String())
		}

		recBare := httptest.NewRecorder()
		h.ServeHTTP(recBare, httptest.NewRequest(http.MethodPost, "/api", nil))
		if recBare.Code != http.StatusNotFound {
			t.Errorf("POST /api = %d, want 404", recBare.Code)
		}

		recRoot := httptest.NewRecorder()
		h.ServeHTTP(recRoot, httptest.NewRequest(http.MethodGet, "/", nil))
		if recRoot.Code != http.StatusNotFound {
			t.Errorf("GET / = %d, want 404", recRoot.Code)
		}
	})

	t.Run("healthz and readyz probes", func(t *testing.T) {
		hOK := newRootHandler(apiHandler, nil, rootOptions{readyCheck: func(context.Context) error { return nil }})

		recHealth := httptest.NewRecorder()
		hOK.ServeHTTP(recHealth, httptest.NewRequest(http.MethodGet, "/healthz", nil))
		if recHealth.Code != http.StatusOK || strings.TrimSpace(recHealth.Body.String()) != `{"status":"ok"}` {
			t.Errorf("GET /healthz = (%d, %q), want (200, {\"status\":\"ok\"})", recHealth.Code, recHealth.Body.String())
		}

		recReadyOK := httptest.NewRecorder()
		hOK.ServeHTTP(recReadyOK, httptest.NewRequest(http.MethodGet, "/readyz", nil))
		if recReadyOK.Code != http.StatusOK || strings.TrimSpace(recReadyOK.Body.String()) != `{"status":"ok"}` {
			t.Errorf("GET /readyz (ok) = (%d, %q), want (200, {\"status\":\"ok\"})", recReadyOK.Code, recReadyOK.Body.String())
		}

		hNil := newRootHandler(apiHandler, nil, rootOptions{})
		recReadyNil := httptest.NewRecorder()
		hNil.ServeHTTP(recReadyNil, httptest.NewRequest(http.MethodGet, "/readyz", nil))
		if recReadyNil.Code != http.StatusServiceUnavailable || strings.TrimSpace(recReadyNil.Body.String()) != `{"status":"unavailable"}` {
			t.Errorf("GET /readyz (nil) = (%d, %q), want (503, {\"status\":\"unavailable\"})", recReadyNil.Code, recReadyNil.Body.String())
		}

		hFail := newRootHandler(apiHandler, nil, rootOptions{readyCheck: func(context.Context) error { return errors.New("db down") }})
		recReadyFail := httptest.NewRecorder()
		hFail.ServeHTTP(recReadyFail, httptest.NewRequest(http.MethodGet, "/readyz", nil))
		if recReadyFail.Code != http.StatusServiceUnavailable || strings.Contains(recReadyFail.Body.String(), "db down") {
			t.Errorf("GET /readyz (fail) = (%d, %q), want 503 without detail", recReadyFail.Code, recReadyFail.Body.String())
		}
	})

	t.Run("SPA static files, fallback, and cache headers", func(t *testing.T) {
		h := newRootHandler(apiHandler, staticFS, rootOptions{readyCheck: func(context.Context) error { return nil }})

		tests := []struct {
			name      string
			method    string
			target    string
			wantCode  int
			wantBody  string
			wantCache string
		}{
			{"api route", http.MethodGet, "/api/signin", http.StatusOK, "api:/signin", ""},
			{"bare /api", http.MethodGet, "/api", http.StatusNotFound, "", ""},
			{"root", http.MethodGet, "/", http.StatusOK, "<html>spa</html>", "no-cache"},
			{"direct index.html no redirect", http.MethodGet, "/index.html", http.StatusOK, "<html>spa</html>", "no-cache"},
			{"static file", http.MethodGet, "/favicon.svg", http.StatusOK, "<svg/>", ""},
			{"hashed asset", http.MethodGet, "/assets/app-123.js", http.StatusOK, "console.log(1)", "public, max-age=31536000, immutable"},
			{"missing asset", http.MethodGet, "/assets/missing.js", http.StatusNotFound, "", ""},
			{"bare /assets directory", http.MethodGet, "/assets", http.StatusNotFound, "", ""},
			{"SPA route", http.MethodGet, "/bookmarks/123", http.StatusOK, "<html>spa</html>", "no-cache"},
			{"SPA route colliding with API path", http.MethodGet, "/auth/google/callback?code=abc", http.StatusOK, "<html>spa</html>", "no-cache"},
			{"HEAD on SPA route", http.MethodHead, "/bookmarks", http.StatusOK, "", "no-cache"},
			{"POST on SPA route", http.MethodPost, "/bookmarks", http.StatusMethodNotAllowed, "", ""},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, httptest.NewRequest(tt.method, tt.target, nil))
				if rec.Code != tt.wantCode {
					t.Errorf("status = %d, want %d", rec.Code, tt.wantCode)
				}
				if tt.wantBody != "" && rec.Body.String() != tt.wantBody {
					t.Errorf("body = %q, want %q", rec.Body.String(), tt.wantBody)
				}
				if tt.wantCache != "" && rec.Header().Get("Cache-Control") != tt.wantCache {
					t.Errorf("Cache-Control = %q, want %q", rec.Header().Get("Cache-Control"), tt.wantCache)
				}
				if tt.wantCode == http.StatusNotFound && rec.Header().Get("Cache-Control") != "" {
					t.Errorf("404 response must not set Cache-Control, got %q", rec.Header().Get("Cache-Control"))
				}
			})
		}
	})
}

func TestDefaultRateLimitRules_ExpensiveEndpoints(t *testing.T) {
	tests := []struct {
		name   string
		method string
		path   string
		limit  int
	}{
		{"export", http.MethodGet, "/api/bookmarks/export", 5},
		{"import", http.MethodPost, "/api/bookmarks/import", 5},
		{"refresh-meta", http.MethodPost, "/api/bookmarks/abc-123/refresh-meta", 10},
		{"update bookmark", http.MethodPut, "/api/bookmarks/abc-123", 30},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newRootHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusOK)
			}), nil, rootOptions{
				rateLimitRules:   defaultRateLimitRules(),
				trustedProxyHops: 1,
				readyCheck:       func(context.Context) error { return nil },
			})

			for i := 0; i < tt.limit; i++ {
				req := httptest.NewRequest(tt.method, tt.path, nil)
				req.RemoteAddr = "203.0.113.10:1234"
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, req)
				if rec.Code != http.StatusOK {
					t.Fatalf("request %d/%d status = %d, want 200", i+1, tt.limit, rec.Code)
				}
			}

			req := httptest.NewRequest(tt.method, tt.path, nil)
			req.RemoteAddr = "203.0.113.10:1234"
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusTooManyRequests {
				t.Fatalf("request %d status = %d, want 429", tt.limit+1, rec.Code)
			}
		})
	}
}

func TestImportBodyLimitException(t *testing.T) {
	readAll := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var maxErr *http.MaxBytesError
		if _, err := io.ReadAll(r.Body); err != nil {
			if errors.As(err, &maxErr) {
				w.WriteHeader(http.StatusRequestEntityTooLarge)
				return
			}
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	h := newRootHandler(readAll, nil, rootOptions{
		readyCheck: func(context.Context) error { return nil },
	})

	// 2 MiB allowed on POST /api/bookmarks/import
	reqImportOK := httptest.NewRequest(http.MethodPost, "/api/bookmarks/import", bytes.NewReader(make([]byte, 2<<20)))
	recImportOK := httptest.NewRecorder()
	h.ServeHTTP(recImportOK, reqImportOK)
	if recImportOK.Code != http.StatusOK {
		t.Errorf("POST /api/bookmarks/import with 2 MiB status = %d, want 200", recImportOK.Code)
	}

	// 12 MiB rejected on POST /api/bookmarks/import
	reqImportBig := httptest.NewRequest(http.MethodPost, "/api/bookmarks/import", bytes.NewReader(make([]byte, 12<<20)))
	recImportBig := httptest.NewRecorder()
	h.ServeHTTP(recImportBig, reqImportBig)
	if recImportBig.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("POST /api/bookmarks/import with 12 MiB status = %d, want 413", recImportBig.Code)
	}

	// 2 MiB still rejected on other /api/ endpoints
	reqOther := httptest.NewRequest(http.MethodPost, "/api/bookmarks", bytes.NewReader(make([]byte, 2<<20)))
	recOther := httptest.NewRecorder()
	h.ServeHTTP(recOther, reqOther)
	if recOther.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("POST /api/bookmarks with 2 MiB status = %d, want 413", recOther.Code)
	}
}

func TestRunSafe_RecoversPanic(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))

	runSafe(logger, "test-worker", func() {
		panic("worker crash")
	})

	out := buf.String()
	if !strings.Contains(out, `"worker":"test-worker"`) || !strings.Contains(out, `"panic":"worker crash"`) {
		t.Errorf("unexpected log output: %s", out)
	}
}

func TestWaitWithTimeout(t *testing.T) {
	t.Run("completes before timeout", func(t *testing.T) {
		var buf bytes.Buffer
		logger := slog.New(slog.NewJSONHandler(&buf, nil))
		var wg sync.WaitGroup
		wg.Add(1)
		go func() {
			defer wg.Done()
		}()
		waitWithTimeout(logger, &wg, time.Second)
		if buf.Len() != 0 {
			t.Errorf("expected no warning log, got %s", buf.String())
		}
	})

	t.Run("logs warning on timeout", func(t *testing.T) {
		var buf bytes.Buffer
		logger := slog.New(slog.NewJSONHandler(&buf, nil))
		block := make(chan struct{})
		defer close(block)
		var wg sync.WaitGroup
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-block
		}()
		waitWithTimeout(logger, &wg, 20*time.Millisecond)
		if !strings.Contains(buf.String(), "did not stop before timeout") {
			t.Errorf("expected timeout warning log, got %s", buf.String())
		}
	})
}

func TestRootHandlerWithSecurityHeaders(t *testing.T) {
	root := newRootHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}), nil, rootOptions{readyCheck: func(context.Context) error { return nil }})
	h := httpmw.SecurityHeaders(false)(root)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("missing X-Content-Type-Options on /healthz")
	}
	if rec.Header().Get("X-Frame-Options") != "DENY" {
		t.Errorf("missing X-Frame-Options on /healthz")
	}
}

func TestParseCommand(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		want    string
		wantErr bool
	}{
		{"no args serves", nil, "serve", false},
		{"empty args serves", []string{}, "serve", false},
		{"migrate", []string{"migrate"}, "migrate", false},
		{"healthcheck", []string{"healthcheck"}, "healthcheck", false},
		{"unknown command", []string{"foo"}, "", true},
		{"extra arg on migrate", []string{"migrate", "extra"}, "", true},
		{"extra arg on healthcheck", []string{"healthcheck", "extra"}, "", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseCommand(tt.args)
			if (err != nil) != tt.wantErr {
				t.Fatalf("parseCommand(%v) err = %v, wantErr %v", tt.args, err, tt.wantErr)
			}
			if got != tt.want {
				t.Fatalf("parseCommand(%v) = %q, want %q", tt.args, got, tt.want)
			}
		})
	}
}

func TestHealthcheckURL(t *testing.T) {
	tests := []struct {
		name    string
		addr    string
		want    string
		wantErr bool
	}{
		{"empty defaults to 8080", "", "http://127.0.0.1:8080/healthz", false},
		{"colon port", ":8080", "http://127.0.0.1:8080/healthz", false},
		{"all interfaces", "0.0.0.0:9090", "http://127.0.0.1:9090/healthz", false},
		{"loopback with custom port", "127.0.0.1:18080", "http://127.0.0.1:18080/healthz", false},
		{"ipv6 wildcard", "[::]:8080", "http://127.0.0.1:8080/healthz", false},
		{"invalid addr", "not-a-host-port", "", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := healthcheckURL(tt.addr)
			if (err != nil) != tt.wantErr {
				t.Fatalf("healthcheckURL(%q) err = %v, wantErr %v", tt.addr, err, tt.wantErr)
			}
			if got != tt.want {
				t.Fatalf("healthcheckURL(%q) = %q, want %q", tt.addr, got, tt.want)
			}
		})
	}
}

func TestRunHealthcheck(t *testing.T) {
	t.Run("returns nil on 200", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/healthz" {
				t.Errorf("path = %q, want /healthz", r.URL.Path)
			}
			w.WriteHeader(http.StatusOK)
		}))
		defer srv.Close()

		addr := strings.TrimPrefix(srv.URL, "http://")
		getenv := func(k string) string {
			if k == "SERVER_ADDR" {
				return addr
			}
			return ""
		}
		if err := runHealthcheck(context.Background(), getenv); err != nil {
			t.Fatalf("runHealthcheck() error = %v, want nil", err)
		}
	})

	t.Run("returns error on non-200", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusServiceUnavailable)
		}))
		defer srv.Close()

		addr := strings.TrimPrefix(srv.URL, "http://")
		getenv := func(k string) string {
			if k == "SERVER_ADDR" {
				return addr
			}
			return ""
		}
		if err := runHealthcheck(context.Background(), getenv); err == nil {
			t.Fatal("runHealthcheck() error = nil, want error")
		}
	})
}

func TestRunMigrate_MissingDatabaseURL(t *testing.T) {
	err := runMigrate(context.Background(), func(string) string { return "" })
	if err == nil || !strings.Contains(err.Error(), "DATABASE_URL is required") {
		t.Fatalf("runMigrate() error = %v, want DATABASE_URL is required", err)
	}
}
