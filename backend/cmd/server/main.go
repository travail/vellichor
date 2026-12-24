// Command server is the vellichor backend's entry point: it wires together
// the DB pool, JWT auth, and the ogen-generated HTTP server, then listens for
// requests.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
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

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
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

	server, err := api.NewServer(h, securityHandler)
	if err != nil {
		return fmt.Errorf("build server: %w", err)
	}

	go cleanup.RunVerificationTokens(ctx, db.New(pool), verificationTokenCleanupInterval)

	return serve(ctx, cfg.ServerAddr, server)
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
		log.Printf("listening on %s", addr)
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
		log.Print("shutting down")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		if err := httpServer.Shutdown(shutdownCtx); err != nil {
			return fmt.Errorf("shutdown: %w", err)
		}
		return nil
	}
}
