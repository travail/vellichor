// Command e2eseed prepares a deterministic test user in a *_test PostgreSQL
// database for Playwright E2E tests.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"

	db "github.com/travail/vellichor/backend/internal/db/sqlc"
)

const (
	defaultEmail    = "e2e-user@example.com"
	defaultName     = "e2e-user"
	defaultPassword = "e2e-password-1234"
)

func main() {
	if err := run(context.Background()); err != nil {
		fmt.Fprintf(os.Stderr, "e2eseed: %v\n", err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		return errors.New("TEST_DATABASE_URL is required")
	}
	if err := requireTestDatabase(dsn); err != nil {
		return err
	}

	email := envOrDefault("E2E_USER_EMAIL", defaultEmail)
	name := envOrDefault("E2E_USER_NAME", defaultName)
	password := envOrDefault("E2E_USER_PASSWORD", defaultPassword)

	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	defer pool.Close()

	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("hash password: %w", err)
	}

	queries := db.New(pool)
	user, err := queries.GetUserByEmail(ctx, email)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		user, err = queries.CreateUser(ctx, db.CreateUserParams{
			ID:           uuid.New(),
			Name:         name,
			Email:        email,
			PasswordHash: pgtype.Text{String: string(hash), Valid: true},
		})
		if err != nil {
			return fmt.Errorf("create user: %w", err)
		}
	case err != nil:
		return fmt.Errorf("get user: %w", err)
	default:
		// Keep credentials deterministic across repeated runs.
		if _, err := pool.Exec(ctx, "UPDATE users SET name = $1, password_hash = $2 WHERE id = $3", name, string(hash), user.ID); err != nil {
			return fmt.Errorf("update user: %w", err)
		}
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin cleanup transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if err := cleanupTestUserData(ctx, tx, user.ID); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit cleanup transaction: %w", err)
	}

	return nil
}

// cleanupTestUserData removes the seed user's sessions and bookmarks along with
// any pages or tags left unreferenced. Callers run this inside a transaction
// so partial cleanups never commit and tests can roll back safely.
func cleanupTestUserData(ctx context.Context, tx pgx.Tx, userID uuid.UUID) error {
	if _, err := tx.Exec(ctx, "DELETE FROM refresh_tokens WHERE user_id = $1", userID); err != nil {
		return fmt.Errorf("clear refresh tokens: %w", err)
	}
	if _, err := tx.Exec(ctx, "DELETE FROM bookmarks WHERE user_id = $1", userID); err != nil {
		return fmt.Errorf("clear bookmarks: %w", err)
	}
	if _, err := tx.Exec(ctx, "DELETE FROM pages p WHERE NOT EXISTS (SELECT 1 FROM bookmarks b WHERE b.page_id = p.id)"); err != nil {
		return fmt.Errorf("clear orphan pages: %w", err)
	}
	if _, err := tx.Exec(ctx, "DELETE FROM tags t WHERE NOT EXISTS (SELECT 1 FROM bookmark_tags bt WHERE bt.tag_id = t.id)"); err != nil {
		return fmt.Errorf("clear orphan tags: %w", err)
	}
	return nil
}

func requireTestDatabase(dsn string) error {
	cfg, err := pgconn.ParseConfig(dsn)
	if err != nil {
		return fmt.Errorf("invalid TEST_DATABASE_URL: %w", err)
	}
	if !strings.HasSuffix(cfg.Database, "_test") {
		return fmt.Errorf("refusing to seed database %q: name must end with _test", cfg.Database)
	}
	return nil
}

func envOrDefault(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
