// Command server is the vellichor backend's entry point: it wires together
// the DB pool, JWT auth, and the ogen-generated HTTP server, then listens for
// requests.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/travail/vellichor/backend/internal/api"
	"github.com/travail/vellichor/backend/internal/auth"
	"github.com/travail/vellichor/backend/internal/cleanup"
	"github.com/travail/vellichor/backend/internal/config"
	"github.com/travail/vellichor/backend/internal/crypto"
	db "github.com/travail/vellichor/backend/internal/db/sqlc"
	"github.com/travail/vellichor/backend/internal/googleauth"
	"github.com/travail/vellichor/backend/internal/handler"
	"github.com/travail/vellichor/backend/internal/httpmw"
	"github.com/travail/vellichor/backend/internal/pagemeta"
)

// shutdownTimeout is how long in-flight requests get to finish once a
// shutdown signal arrives before the server is closed forcibly.
const shutdownTimeout = 10 * time.Second

// HTTP server timeouts guard against slowloris and stuck connections.
const (
	readHeaderTimeout = 5 * time.Second
	readTimeout       = 15 * time.Second
	writeTimeout      = 30 * time.Second
	idleTimeout       = 60 * time.Second
)

// jwtTTL is how long issued JWTs remain valid.
const jwtTTL = 24 * time.Hour

// verificationTokenCleanupInterval is how often expired verification_tokens
// rows are purged. It matches the tokens' own TTL (see
// internal/handler.verificationTokenTTL), since expired rows can't
// accumulate faster than that.
const verificationTokenCleanupInterval = time.Hour

// readinessTimeout bounds each /readyz database ping.
const readinessTimeout = 2 * time.Second

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(logger)

	if err := run(logger); err != nil {
		slog.Error("server exited with error", "error", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	cfg, err := config.FromEnv(os.Getenv)
	if err != nil {
		return err
	}

	pool, err := pgxpool.New(ctx, cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("connect to database: %w", err)
	}
	defer pool.Close()

	emailCipher, err := crypto.NewEmailCipher(cfg.EmailCipherKey)
	if err != nil {
		return fmt.Errorf("build email cipher: %w", err)
	}

	tokens := auth.NewTokenService(cfg.JWTSecret, jwtTTL)
	securityHandler := auth.NewSecurityHandler(tokens)
	h := handler.New(pool, emailCipher, tokens, handler.WithPageMetaFetcher(pagemeta.NewHTTPFetcher()))
	if cfg.Google.Enabled() {
		h.EnableGoogle(googleauth.NewProvider(googleauth.Config{
			ClientID:     cfg.Google.ClientID,
			ClientSecret: cfg.Google.ClientSecret,
			RedirectURL:  cfg.Google.RedirectURL,
		}, nil), cfg.JWTSecret)
	}

	server, err := api.NewServer(
		h,
		securityHandler,
		api.WithErrorHandler(httpmw.NewErrorHandler()),
		api.WithNotFound(httpmw.NotFoundHandler()),
		api.WithMethodNotAllowed(httpmw.MethodNotAllowedHandler()),
	)
	if err != nil {
		return fmt.Errorf("build server: %w", err)
	}

	var staticFS fs.FS
	if cfg.StaticDir != "" {
		if err := validateStaticDir(cfg.StaticDir); err != nil {
			return err
		}
		staticFS = os.DirFS(cfg.StaticDir)
	}

	cleanupCtx, cancelCleanup := context.WithCancel(ctx)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		cleanup.RunVerificationTokens(cleanupCtx, db.New(pool), verificationTokenCleanupInterval)
	}()
	// Defers run LIFO, so cancelCleanup and wg.Wait finish before pool.Close.
	defer wg.Wait()
	defer cancelCleanup()

	root := newRootHandler(server, staticFS, pool.Ping)
	wrapped := httpmw.RequestID(httpmw.AccessLog(logger)(root))

	return serve(ctx, cfg.ServerAddr, wrapped)
}

// validateStaticDir checks that dir exists and contains an index.html file so
// misconfigured STATIC_DIR values fail fast at startup.
func validateStaticDir(dir string) error {
	info, err := os.Stat(dir)
	if err != nil {
		return fmt.Errorf("static dir %q: %w", dir, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("static dir %q: not a directory", dir)
	}
	indexPath := filepath.Join(dir, "index.html")
	indexInfo, err := os.Stat(indexPath)
	if err != nil {
		return fmt.Errorf("static dir %q: %w", dir, err)
	}
	if !indexInfo.Mode().IsRegular() {
		return fmt.Errorf("static dir %q: index.html is not a regular file", dir)
	}
	return nil
}

// newRootHandler mounts health probes, the API under /api/ (stripping the
// prefix) and, when staticFS is non-nil, serves the built SPA for all other
// paths. When readyCheck is nil, /readyz responds with 503 Service Unavailable.
func newRootHandler(apiHandler http.Handler, staticFS fs.FS, readyCheck func(context.Context) error) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		writeStatusJSON(w, http.StatusOK, "ok")
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		if readyCheck == nil {
			writeStatusJSON(w, http.StatusServiceUnavailable, "unavailable")
			return
		}
		checkCtx, cancel := context.WithTimeout(r.Context(), readinessTimeout)
		defer cancel()
		if err := readyCheck(checkCtx); err != nil {
			slog.ErrorContext(r.Context(), "readiness check failed",
				"request_id", httpmw.RequestIDFromContext(r.Context()),
				"error", err,
			)
			writeStatusJSON(w, http.StatusServiceUnavailable, "unavailable")
			return
		}
		writeStatusJSON(w, http.StatusOK, "ok")
	})
	// Return 404 for bare /api instead of ServeMux's automatic 301 to /api/.
	mux.HandleFunc("/api", http.NotFound)
	mux.Handle("/api/", http.StripPrefix("/api", apiHandler))
	if staticFS != nil {
		mux.Handle("/", newSPAHandler(staticFS))
	}
	return mux
}

func writeStatusJSON(w http.ResponseWriter, code int, status string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"status": status})
}

// newSPAHandler serves static files from fsys and falls back to index.html for
// client-side routes. Missing files under /assets/ return 404 instead of
// falling back to HTML.
func newSPAHandler(fsys fs.FS) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
			return
		}

		clean := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if clean == "" || clean == "index.html" {
			serveIndexHTML(w, r, fsys)
			return
		}

		isAsset := clean == "assets" || strings.HasPrefix(clean, "assets/")
		info, err := fs.Stat(fsys, clean)
		if err != nil || info.IsDir() {
			if isAsset {
				http.NotFound(w, r)
				return
			}
			serveIndexHTML(w, r, fsys)
			return
		}

		if isAsset {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		http.ServeFileFS(w, r, fsys, clean)
	})
}

// serveIndexHTML writes index.html directly via http.ServeContent so requests to
// /index.html do not trigger http.ServeFileFS's redirect to ./.
func serveIndexHTML(w http.ResponseWriter, r *http.Request, fsys fs.FS) {
	data, err := fs.ReadFile(fsys, "index.html")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	var modTime time.Time
	if info, err := fs.Stat(fsys, "index.html"); err == nil {
		modTime = info.ModTime()
	}
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeContent(w, r, "index.html", modTime, bytes.NewReader(data))
}

// newHTTPServer builds the http.Server with explicit timeouts.
func newHTTPServer(addr string, handler http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       readTimeout,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       idleTimeout,
	}
}

// serve runs an HTTP server on addr until ctx is done, at which point it
// shuts the server down gracefully, giving in-flight requests up to
// shutdownTimeout to finish.
func serve(ctx context.Context, addr string, handler http.Handler) error {
	httpServer := newHTTPServer(addr, handler)

	serveErr := make(chan error, 1)
	go func() {
		slog.Info("listening", "addr", addr)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serveErr <- fmt.Errorf("serve: %w", err)
			return
		}
		serveErr <- nil
	}()

	select {
	case err := <-serveErr:
		return err
	case <-ctx.Done():
		slog.Info("shutting down")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		if err := httpServer.Shutdown(shutdownCtx); err != nil {
			return fmt.Errorf("shutdown: %w", err)
		}
		return nil
	}
}
