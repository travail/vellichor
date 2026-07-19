// Command server is the vellichor backend's entry point: it wires together
// the DB pool, JWT auth, and the ogen-generated HTTP server, then listens for
// requests.
package main

import (
	"context"
	"encoding/base64"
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
	"github.com/travail/vellichor/backend/internal/crypto"
	db "github.com/travail/vellichor/backend/internal/db/sqlc"
	"github.com/travail/vellichor/backend/internal/handler"
)

// shutdownTimeout is how long in-flight requests get to finish once a
// shutdown signal arrives before the server is closed forcibly.
const shutdownTimeout = 10 * time.Second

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

	databaseURL, err := requireEnv("DATABASE_URL")
	if err != nil {
		return err
	}
	jwtSecret, err := requireEnv("JWT_SECRET")
	if err != nil {
		return err
	}
	emailCipherKeyB64, err := requireEnv("EMAIL_CIPHER_KEY")
	if err != nil {
		return err
	}
	emailCipherKey, err := base64.StdEncoding.DecodeString(emailCipherKeyB64)
	if err != nil {
		return fmt.Errorf("decode EMAIL_CIPHER_KEY: %w", err)
	}
	addr := os.Getenv("SERVER_ADDR")
	if addr == "" {
		addr = ":8080"
	}

	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		return fmt.Errorf("connect to database: %w", err)
	}
	defer pool.Close()

	emailCipher, err := crypto.NewEmailCipher(emailCipherKey)
	if err != nil {
		return fmt.Errorf("build email cipher: %w", err)
	}

	tokens := auth.NewTokenService([]byte(jwtSecret), jwtTTL)
	securityHandler := auth.NewSecurityHandler(tokens)
	h := handler.New(pool, emailCipher, tokens)

	server, err := api.NewServer(h, securityHandler)
	if err != nil {
		return fmt.Errorf("build server: %w", err)
	}

	go cleanup.RunVerificationTokens(ctx, db.New(pool), verificationTokenCleanupInterval)

	return serve(ctx, addr, server)
}

// serve runs an HTTP server on addr until ctx is done, at which point it
// shuts the server down gracefully, giving in-flight requests up to
// shutdownTimeout to finish.
func serve(ctx context.Context, addr string, handler http.Handler) error {
	httpServer := &http.Server{Addr: addr, Handler: handler}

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

// requireEnv returns the value of the named environment variable, or an
// error if it is unset or empty.
func requireEnv(name string) (string, error) {
	v := os.Getenv(name)
	if v == "" {
		return "", fmt.Errorf("%s must be set", name)
	}
	return v, nil
}
