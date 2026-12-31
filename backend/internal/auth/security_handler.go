package auth

import (
	"context"
	"errors"
	"log/slog"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/travail/vellichor/backend/internal/api"
	"github.com/travail/vellichor/backend/internal/httpmw"
)

// userIDContextKey is the context key under which the authenticated user ID
// is stored, mirroring the unexported-key style ogen itself uses.
type userIDContextKey struct{}

// TokenVersionChecker looks up a user's current token_version so revoked
// access JWTs are rejected immediately.
type TokenVersionChecker interface {
	GetUserTokenVersion(ctx context.Context, userID uuid.UUID) (int32, error)
}

// SecurityHandlerOption configures optional SecurityHandler behavior.
type SecurityHandlerOption func(*SecurityHandler)

// WithTokenVersionChecker enables immediate JWT revocation checks against the
// backing store's users.token_version column.
func WithTokenVersionChecker(checker TokenVersionChecker) SecurityHandlerOption {
	return func(s *SecurityHandler) {
		s.versions = checker
	}
}

// SecurityHandler implements api.SecurityHandler's cookieAuth scheme by
// validating JWTs carried in the vellichor_access HttpOnly cookie.
type SecurityHandler struct {
	tokens   *TokenService
	versions TokenVersionChecker
}

// NewSecurityHandler builds a SecurityHandler backed by tokens.
func NewSecurityHandler(tokens *TokenService, opts ...SecurityHandlerOption) *SecurityHandler {
	s := &SecurityHandler{tokens: tokens}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s
}

// HandleCookieAuth implements api.SecurityHandler. On success, the
// authenticated user ID is stashed into the returned context, retrievable via
// UserIDFromContext. On failure, the returned error causes ogen to respond
// with 401 (ogenerrors.SecurityError).
func (s *SecurityHandler) HandleCookieAuth(ctx context.Context, _ api.OperationName, t api.CookieAuth) (context.Context, error) {
	claims, err := s.tokens.Parse(t.APIKey)
	if err != nil {
		return ctx, err
	}
	if s.versions != nil {
		currentVersion, err := s.versions.GetUserTokenVersion(ctx, claims.UserID)
		if err != nil {
			if !errors.Is(err, pgx.ErrNoRows) {
				slog.ErrorContext(ctx, "failed to check token version",
					"request_id", httpmw.RequestIDFromContext(ctx),
					"error", err,
				)
			}
			return ctx, err
		}
		if currentVersion != claims.TokenVersion {
			return ctx, errors.New("auth: token version mismatch")
		}
	}
	return context.WithValue(ctx, userIDContextKey{}, claims.UserID), nil
}

// UserIDFromContext returns the authenticated user ID stashed into ctx by
// HandleCookieAuth, if any.
func UserIDFromContext(ctx context.Context) (uuid.UUID, bool) {
	userID, ok := ctx.Value(userIDContextKey{}).(uuid.UUID)
	return userID, ok
}
