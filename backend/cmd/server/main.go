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
	"net"
	"net/http"
	"os"
	"os/signal"
	"path"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/travail/vellichor/backend/internal/api"
	"github.com/travail/vellichor/backend/internal/auth"
	"github.com/travail/vellichor/backend/internal/cleanup"
	"github.com/travail/vellichor/backend/internal/config"
	"github.com/travail/vellichor/backend/internal/crypto"
	"github.com/travail/vellichor/backend/internal/googleauth"
	"github.com/travail/vellichor/backend/internal/handler"
	"github.com/travail/vellichor/backend/internal/httpmw"
	"github.com/travail/vellichor/backend/internal/metrics"
	"github.com/travail/vellichor/backend/internal/pagemeta"
	"github.com/travail/vellichor/backend/internal/ratelimit"
	"github.com/travail/vellichor/backend/internal/repository"
	"github.com/travail/vellichor/backend/internal/service"
	"github.com/travail/vellichor/backend/migrations"
)

// shutdownTimeout is how long in-flight requests get to finish once a
// shutdown signal arrives before the server is closed forcibly.
const shutdownTimeout = 10 * time.Second

// cleanupShutdownTimeout bounds how long shutdown waits for background
// workers and cleanup goroutines to exit.
const cleanupShutdownTimeout = 5 * time.Second

// maxAPIBodyBytes caps the size of incoming /api/ request bodies.
const maxAPIBodyBytes = 1 << 20 // 1 MiB

// maxImportBodyBytes caps the size of POST /api/bookmarks/import multipart
// requests (10 MiB file limit + 1 MiB multipart framing overhead).
const maxImportBodyBytes = 11 << 20 // 11 MiB

// importDeadlineTimeout extends read/write deadlines only for
// POST /api/bookmarks/import so 10 MiB uploads and up to 5000-row imports
// complete without relaxing the global slowloris timeouts.
const importDeadlineTimeout = 2 * time.Minute

// HTTP server timeouts guard against slowloris and stuck connections.
const (
	readHeaderTimeout = 5 * time.Second
	readTimeout       = 15 * time.Second
	writeTimeout      = 30 * time.Second
	idleTimeout       = 60 * time.Second
)

// accessTokenTTL is how long issued access JWTs remain valid.
const accessTokenTTL = 15 * time.Minute

// refreshTokenTTL is how long issued refresh tokens remain valid.
const refreshTokenTTL = 30 * 24 * time.Hour

// verificationTokenCleanupInterval is how often expired verification_tokens
// rows are purged. It matches the tokens' own TTL (see
// verificationTokenTTL in internal/service/auth.go), since expired rows can't
// accumulate faster than that.
const verificationTokenCleanupInterval = time.Hour

// readinessTimeout bounds each /readyz database ping.
const readinessTimeout = 2 * time.Second

// healthcheckTimeout bounds the /healthz probe performed by the healthcheck subcommand.
const healthcheckTimeout = 2 * time.Second

// authRecordCleanupInterval is how often expired refresh tokens, oauth states,
// and idle rate limiter buckets are purged.
const authRecordCleanupInterval = 15 * time.Minute

// orphanCleanupInterval is how often unreferenced pages and tags are purged.
const orphanCleanupInterval = time.Hour

// orphanGracePeriod protects recently created or refreshed pages and tags from
// concurrent deletion during cleanup.
const orphanGracePeriod = time.Hour

const rateLimitMaxIdle = 10 * time.Minute

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(logger)

	cmd, err := parseCommand(os.Args[1:])
	if err != nil {
		slog.Error("invalid command", "error", err)
		os.Exit(1)
	}

	switch cmd {
	case "serve":
		err = run(logger)
	case "migrate":
		ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
		err = runMigrate(ctx, os.Getenv)
		stop()
	case "healthcheck":
		ctx, cancel := context.WithTimeout(context.Background(), healthcheckTimeout)
		err = runHealthcheck(ctx, os.Getenv)
		cancel()
	}

	if err != nil {
		slog.Error("server exited with error", "command", cmd, "error", err)
		os.Exit(1)
	}
}

// parseCommand maps CLI arguments to one of the supported subcommands:
// "serve" (no arguments), "migrate", or "healthcheck". Unknown commands or
// unexpected extra arguments fail fast.
func parseCommand(args []string) (string, error) {
	if len(args) == 0 {
		return "serve", nil
	}
	if len(args) > 1 {
		return "", fmt.Errorf("unexpected extra arguments: %v", args[1:])
	}
	switch args[0] {
	case "migrate", "healthcheck":
		return args[0], nil
	default:
		return "", fmt.Errorf("unknown command %q (expected migrate or healthcheck)", args[0])
	}
}

// openPool parses dsn, applies any non-zero tuning options from poolCfg, and
// returns a new pgxpool.Pool.
func openPool(ctx context.Context, dsn string, poolCfg config.DBPool) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("parse database config: %w", err)
	}
	if poolCfg.MaxConns > 0 {
		cfg.MaxConns = poolCfg.MaxConns
	}
	if poolCfg.MinConns > 0 {
		cfg.MinConns = poolCfg.MinConns
	}
	if poolCfg.MaxConnLifetime > 0 {
		cfg.MaxConnLifetime = poolCfg.MaxConnLifetime
	}
	if poolCfg.MaxConnIdleTime > 0 {
		cfg.MaxConnIdleTime = poolCfg.MaxConnIdleTime
	}
	if poolCfg.HealthCheckPeriod > 0 {
		cfg.HealthCheckPeriod = poolCfg.HealthCheckPeriod
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("connect to database: %w", err)
	}
	return pool, nil
}

// runMigrate applies embedded goose migrations using only DATABASE_URL so that
// migrate containers do not need server secrets such as JWT_SECRET.
func runMigrate(ctx context.Context, getenv func(string) string) error {
	dsn := getenv(config.EnvDatabaseURL)
	if dsn == "" {
		return fmt.Errorf("%s is required", config.EnvDatabaseURL)
	}

	pool, err := openPool(ctx, dsn, config.DBPool{})
	if err != nil {
		return err
	}
	defer pool.Close()

	db := stdlib.OpenDBFromPool(pool)
	defer func() { _ = db.Close() }()

	goose.SetBaseFS(migrations.FS)
	if err := goose.SetDialect("postgres"); err != nil {
		return fmt.Errorf("set goose dialect: %w", err)
	}
	if err := goose.UpContext(ctx, db, "."); err != nil {
		return fmt.Errorf("run migrations: %w", err)
	}
	return nil
}

// healthcheckURL converts a SERVER_ADDR listen address into a loopback /healthz
// URL for the healthcheck subcommand.
func healthcheckURL(addr string) (string, error) {
	if addr == "" {
		addr = config.DefaultServerAddr
	}
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "", fmt.Errorf("parse %s %q: %w", config.EnvServerAddr, addr, err)
	}
	return "http://" + net.JoinHostPort("127.0.0.1", port) + "/healthz", nil
}

func runHealthcheck(ctx context.Context, getenv func(string) string) error {
	targetURL, err := healthcheckURL(getenv(config.EnvServerAddr))
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return fmt.Errorf("build healthcheck request: %w", err)
	}
	client := &http.Client{Timeout: healthcheckTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("healthcheck request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("healthcheck returned status %d", resp.StatusCode)
	}
	return nil
}

func run(logger *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	cfg, err := config.FromEnv(os.Getenv)
	if err != nil {
		return err
	}

	pool, err := openPool(ctx, cfg.DatabaseURL, cfg.DBPool)
	if err != nil {
		return err
	}
	defer pool.Close()

	emailCipher, err := crypto.NewEmailCipher(cfg.EmailCipherKey)
	if err != nil {
		return fmt.Errorf("build email cipher: %w", err)
	}

	tokens := auth.NewTokenService(
		cfg.JWTSecret,
		accessTokenTTL,
		auth.WithKeyID(cfg.JWTKeyID),
		auth.WithPreviousKeys(cfg.JWTPreviousKeys),
	)
	store := repository.NewStore(pool)
	reg := metrics.NewRegistry(pool, store, logger)
	apiTokenSvc := service.NewAPITokenService(store)
	securityHandler := auth.NewSecurityHandler(
		tokens,
		auth.WithTokenVersionChecker(store),
		auth.WithAPITokenChecker(apiTokenSvc),
	)
	sessionCfg := auth.SessionCookieConfig{
		Secure:     cfg.CookieSecure,
		AccessTTL:  accessTokenTTL,
		RefreshTTL: refreshTokenTTL,
	}
	bookmarkOpts := []service.BookmarkOption{
		service.WithPageMetaLeaseSeconds(pagemeta.DefaultLeaseSeconds),
	}
	var metaWorker *pagemeta.Worker
	if !cfg.PageMetaDisabled {
		metaWorker = pagemeta.NewWorker(
			store,
			pagemeta.NewHTTPFetcher(),
			pagemeta.WithOnFetchResult(reg.RecordPageMetaFetch),
		)
		bookmarkOpts = append(bookmarkOpts, service.WithPageMetaNotifier(metaWorker.Notify))
	}
	bookmarkSvc := service.NewBookmarkService(store, bookmarkOpts...)
	authSvc := service.NewAuthService(store, emailCipher, tokens, refreshTokenTTL)
	tagSvc := service.NewTagService(store)
	h := handler.New(
		bookmarkSvc,
		authSvc,
		tagSvc,
		handler.WithSessionCookieConfig(sessionCfg),
		handler.WithAPITokenService(apiTokenSvc),
	)
	if cfg.Google.Enabled() {
		h.EnableGoogle(googleauth.NewProvider(googleauth.Config{
			ClientID:     cfg.Google.ClientID,
			ClientSecret: cfg.Google.ClientSecret,
			RedirectURL:  cfg.Google.RedirectURL,
		}, nil), cfg.OAuthStateSecret)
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

	if cfg.MetricsAddr != "" {
		metricsLn, err := net.Listen("tcp", cfg.MetricsAddr)
		if err != nil {
			return fmt.Errorf("listen metrics on %s: %w", cfg.MetricsAddr, err)
		}
		metricsServer := newHTTPServer(cfg.MetricsAddr, reg.Handler())
		go func() {
			logger.Info("metrics listening", "addr", metricsLn.Addr().String())
			if err := metricsServer.Serve(metricsLn); err != nil && !errors.Is(err, http.ErrServerClosed) {
				logger.Error("metrics server exited with error", "error", err)
			}
		}()
		// Deferred after pool.Close() so LIFO order shuts down /metrics first.
		defer func() {
			shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
			defer cancel()
			if err := metricsServer.Shutdown(shutdownCtx); err != nil {
				logger.Warn("metrics server shutdown failed", "error", err)
			}
		}()
	}

	cleanupCtx, cancelCleanup := context.WithCancel(ctx)
	var wg sync.WaitGroup
	if metaWorker != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			runSafe(logger, "pagemeta-worker", func() {
				metaWorker.Run(cleanupCtx)
			})
		}()
	}
	wg.Add(3)
	go func() {
		defer wg.Done()
		runSafe(logger, "cleanup-verification-tokens", func() {
			cleanup.RunVerificationTokens(cleanupCtx, store, verificationTokenCleanupInterval)
		})
	}()
	go func() {
		defer wg.Done()
		runSafe(logger, "cleanup-auth-records", func() {
			cleanup.RunAuthRecords(cleanupCtx, store, authRecordCleanupInterval)
		})
	}()
	go func() {
		defer wg.Done()
		runSafe(logger, "cleanup-orphans", func() {
			cleanup.RunOrphans(
				cleanupCtx,
				store,
				orphanCleanupInterval,
				orphanGracePeriod,
				cleanup.WithOnDeleted(reg.RecordCleanupDeleted),
			)
		})
	}()

	rules := defaultRateLimitRules()
	for i := range rules {
		method, rulePath := rules[i].Method, rules[i].Path
		rules[i].OnReject = func() {
			reg.RecordRateLimitRejected(method, rulePath)
		}
		wg.Add(1)
		go func(l *ratelimit.Limiter) {
			defer wg.Done()
			runSafe(logger, "cleanup-ratelimit", func() {
				l.RunCleanup(cleanupCtx, authRecordCleanupInterval, rateLimitMaxIdle)
			})
		}(rules[i].Limiter)
	}
	// Defers run LIFO, so cancelCleanup and waitWithTimeout finish before pool.Close.
	defer waitWithTimeout(logger, &wg, cleanupShutdownTimeout)
	defer cancelCleanup()

	opts := rootOptions{
		rateLimitRules:   rules,
		allowedOrigins:   cfg.AllowedOrigins,
		trustProxy:       cfg.TrustProxy,
		trustedProxyHops: cfg.TrustedProxyHops,
		readyCheck:       pool.Ping,
	}
	root := newRootHandler(server, staticFS, opts)
	handlerChain := httpmw.RequestID(
		httpmw.AccessLog(logger)(
			httpmw.Recover(logger)(
				httpmw.SecurityHeaders(cfg.TrustProxy)(root),
			),
		),
	)
	return serve(ctx, cfg.ServerAddr, handlerChain)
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

type rootOptions struct {
	rateLimitRules   []ratelimit.Rule
	allowedOrigins   []string
	trustProxy       bool
	trustedProxyHops int
	readyCheck       func(context.Context) error
}

func defaultRateLimitRules() []ratelimit.Rule {
	return []ratelimit.Rule{
		{Method: http.MethodPost, Path: "/api/signup", Limiter: ratelimit.New(5, time.Minute)},
		{Method: http.MethodPost, Path: "/api/signin", Limiter: ratelimit.New(10, time.Minute)},
		{Method: http.MethodGet, Path: "/api/signup/verify/", Prefix: true, Limiter: ratelimit.New(20, time.Minute)},
		{Method: http.MethodPost, Path: "/api/signup/complete", Limiter: ratelimit.New(10, time.Minute)},
		{Method: http.MethodGet, Path: "/api/auth/google", Limiter: ratelimit.New(20, time.Minute)},
		{Method: http.MethodPost, Path: "/api/auth/google/callback", Limiter: ratelimit.New(10, time.Minute)},
		{Method: http.MethodPost, Path: "/api/auth/refresh", Limiter: ratelimit.New(30, time.Minute)},
		{Method: http.MethodPost, Path: "/api/auth/logout", Limiter: ratelimit.New(30, time.Minute)},
		{Method: http.MethodPost, Path: "/api/auth/password-reset", Limiter: ratelimit.New(5, time.Minute)},
		{Method: http.MethodPost, Path: "/api/auth/password-reset/confirm", Limiter: ratelimit.New(10, time.Minute)},
		{Method: http.MethodPost, Path: "/api/users/me/email-change", Limiter: ratelimit.New(5, time.Minute)},
		{Method: http.MethodPost, Path: "/api/users/me/email-change/confirm", Limiter: ratelimit.New(10, time.Minute)},
		{Method: http.MethodPost, Path: "/api/users/me/google/link", Limiter: ratelimit.New(10, time.Minute)},
		{Method: http.MethodDelete, Path: "/api/users/me/google", Limiter: ratelimit.New(5, time.Minute)},
		{Method: http.MethodPut, Path: "/api/users/me/password", Limiter: ratelimit.New(5, time.Minute)},
		{Method: http.MethodGet, Path: "/api/users/me/sessions", Limiter: ratelimit.New(30, time.Minute)},
		{Method: http.MethodDelete, Path: "/api/users/me/sessions", Limiter: ratelimit.New(10, time.Minute)},
		{Method: http.MethodDelete, Path: "/api/users/me/sessions/", Prefix: true, Limiter: ratelimit.New(20, time.Minute)},
		{Method: http.MethodDelete, Path: "/api/users/me", Limiter: ratelimit.New(5, time.Minute)},
		{Method: http.MethodGet, Path: "/api/tokens", Limiter: ratelimit.New(30, time.Minute)},
		{Method: http.MethodPost, Path: "/api/tokens", Limiter: ratelimit.New(10, time.Minute)},
		{Method: http.MethodDelete, Path: "/api/tokens/", Prefix: true, Limiter: ratelimit.New(30, time.Minute)},
		{Method: http.MethodGet, Path: "/api/bookmarks/export", Limiter: ratelimit.New(5, time.Minute)},
		{Method: http.MethodPost, Path: "/api/bookmarks/import", Limiter: ratelimit.New(5, time.Minute)},
		{Method: http.MethodGet, Path: "/api/bookmarks/@", Prefix: true, Limiter: ratelimit.New(30, time.Minute)},
		{Method: http.MethodGet, Path: "/api/bookmarks", Limiter: ratelimit.New(60, time.Minute)},
		{Method: http.MethodPost, Path: "/api/bookmarks", Limiter: ratelimit.New(30, time.Minute)},
		{Method: http.MethodPut, Path: "/api/bookmarks/", Prefix: true, Limiter: ratelimit.New(30, time.Minute)},
		// Matches POST /api/bookmarks/{id}/refresh-meta (POST /api/bookmarks/import is matched above).
		{Method: http.MethodPost, Path: "/api/bookmarks/", Prefix: true, Limiter: ratelimit.New(10, time.Minute)},
	}
}

// newRootHandler mounts health probes, the API under /api/ (wrapping it with
// rate limiting, CSRF protection, and cookie jar middleware before stripping
// the prefix) and, when staticFS is non-nil, serves the built SPA for all
// other paths. When opts.readyCheck is nil, /readyz responds with 503 Service
// Unavailable.
func newRootHandler(apiHandler http.Handler, staticFS fs.FS, opts rootOptions) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		writeStatusJSON(r.Context(), w, http.StatusOK, "ok")
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		if opts.readyCheck == nil {
			writeStatusJSON(r.Context(), w, http.StatusServiceUnavailable, "unavailable")
			return
		}
		checkCtx, cancel := context.WithTimeout(r.Context(), readinessTimeout)
		defer cancel()
		if err := opts.readyCheck(checkCtx); err != nil {
			slog.ErrorContext(r.Context(), "readiness check failed",
				"request_id", httpmw.RequestIDFromContext(r.Context()),
				"error", err,
			)
			writeStatusJSON(r.Context(), w, http.StatusServiceUnavailable, "unavailable")
			return
		}
		writeStatusJSON(r.Context(), w, http.StatusOK, "ok")
	})
	// Return 404 for bare /api instead of ServeMux's automatic 301 to /api/.
	mux.HandleFunc("/api", http.NotFound)
	defaultLimited := httpmw.MaxBodyBytes(maxAPIBodyBytes)(http.StripPrefix("/api", apiHandler))
	importLimited := httpmw.MaxBodyBytes(maxImportBodyBytes)(http.StripPrefix("/api", apiHandler))
	apiDispatch := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/api/bookmarks/import" {
			rc := http.NewResponseController(w)
			deadline := time.Now().Add(importDeadlineTimeout)
			if err := rc.SetReadDeadline(deadline); err != nil && !errors.Is(err, http.ErrNotSupported) {
				slog.WarnContext(r.Context(), "extend import read deadline failed", "error", err)
			}
			if err := rc.SetWriteDeadline(deadline); err != nil && !errors.Is(err, http.ErrNotSupported) {
				slog.WarnContext(r.Context(), "extend import write deadline failed", "error", err)
			}
			importLimited.ServeHTTP(w, r)
			return
		}
		defaultLimited.ServeHTTP(w, r)
	})
	wrapped := ratelimit.Middleware(
		opts.rateLimitRules,
		opts.trustProxy,
		opts.trustedProxyHops,
		httpmw.RequestMetadataMiddleware(opts.trustProxy, opts.trustedProxyHops)(
			auth.CSRFMiddleware(
				opts.allowedOrigins,
				opts.trustProxy,
				auth.CookieJarMiddleware(apiDispatch),
			),
		),
	)
	mux.Handle("/api/", wrapped)
	if staticFS != nil {
		mux.Handle("/", newSPAHandler(staticFS))
	}
	return mux
}

func writeStatusJSON(ctx context.Context, w http.ResponseWriter, code int, status string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	if err := json.NewEncoder(w).Encode(map[string]string{"status": status}); err != nil {
		slog.ErrorContext(ctx, "write status response failed",
			"request_id", httpmw.RequestIDFromContext(ctx),
			"error", err,
		)
	}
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

// runSafe executes fn and recovers any panic, logging it with a stack trace so
// a single background worker failure does not crash the server process.
func runSafe(logger *slog.Logger, name string, fn func()) {
	if logger == nil {
		logger = slog.Default()
	}
	defer func() {
		if rec := recover(); rec != nil {
			logger.Error("background worker panicked",
				"worker", name,
				"panic", rec,
				"stack", string(debug.Stack()),
			)
		}
	}()
	fn()
}

// waitWithTimeout waits for wg to finish up to timeout and logs a warning if
// the deadline expires.
func waitWithTimeout(logger *slog.Logger, wg *sync.WaitGroup, timeout time.Duration) {
	if logger == nil {
		logger = slog.Default()
	}
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
		logger.Warn("background workers did not stop before timeout", "timeout", timeout)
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
