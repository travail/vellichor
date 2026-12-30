// Package handler implements the signup verification flow
// (signUp / verifyEmail / completeSignUp) and email/password sign-in
// (signIn) described in spec/openapi.yaml.
package handler

import (
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/travail/vellichor/backend/internal/api"
	"github.com/travail/vellichor/backend/internal/auth"
	"github.com/travail/vellichor/backend/internal/crypto"
	db "github.com/travail/vellichor/backend/internal/db/sqlc"
	"github.com/travail/vellichor/backend/internal/pagemeta"
)

// uniqueViolation is the PostgreSQL error code for a unique constraint
// violation (23505).
const uniqueViolation = "23505"

// isUniqueViolation reports whether err is a PostgreSQL unique constraint
// violation (23505). When constraint is non-empty, it also requires the
// violated constraint name to match.
func isUniqueViolation(err error, constraint string) bool {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != uniqueViolation {
		return false
	}
	return constraint == "" || pgErr.ConstraintName == constraint
}

// Handler implements the signup and sign-in operations of api.Handler.
// Operations outside these flows are not yet implemented and fall back
// to api.UnimplementedHandler, which responds 501 Not Implemented.
type Handler struct {
	api.UnimplementedHandler

	pool        *pgxpool.Pool
	queries     db.Querier
	emailCipher *crypto.EmailCipher
	tokens      *auth.TokenService
	sessionCfg  auth.SessionCookieConfig
	google      *googleSignIn // nil until EnableGoogle is called
	// meta fetches the metadata of a newly bookmarked page. nil disables the
	// fetch, which is the default.
	meta pagemeta.Fetcher
}

// Option configures optional parts of a Handler.
type Option func(*Handler)

// WithPageMetaFetcher makes CreateBookmark fetch the title, description and
// favicon of pages that have none yet.
func WithPageMetaFetcher(f pagemeta.Fetcher) Option {
	return func(h *Handler) { h.meta = f }
}

// WithSessionCookieConfig configures session cookie attributes and TTLs.
func WithSessionCookieConfig(cfg auth.SessionCookieConfig) Option {
	return func(h *Handler) { h.sessionCfg = cfg }
}

// New builds a Handler. tokens issues the access JWT stored in the HttpOnly
// session cookie by CompleteSignUp, SignIn, AuthGoogleCallback, and
// RefreshSession.
func New(pool *pgxpool.Pool, emailCipher *crypto.EmailCipher, tokens *auth.TokenService, opts ...Option) *Handler {
	h := &Handler{
		pool:        pool,
		queries:     db.New(pool),
		emailCipher: emailCipher,
		tokens:      tokens,
	}
	for _, opt := range opts {
		opt(h)
	}
	return h
}
