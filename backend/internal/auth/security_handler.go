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

type sessionIDContextKey struct{}

// TokenVersionChecker looks up a user's current token_version so revoked
// access JWTs are rejected immediately.
type TokenVersionChecker interface {
	GetUserTokenVersion(ctx context.Context, userID uuid.UUID) (int32, error)
}

// APITokenChecker validates a Personal Access Token against the backing store
// and enforces the required scope. It must return httpmw.ErrInsufficientScope
// when the token is valid but lacks requiredScope.
type APITokenChecker interface {
	AuthenticateAPIToken(ctx context.Context, rawToken, requiredScope string) (uuid.UUID, error)
}

const (
	// ScopeBookmarksRead grants read access to bookmarks and tags.
	ScopeBookmarksRead = "bookmarks:read"
	// ScopeBookmarksWrite grants write access to bookmarks.
	ScopeBookmarksWrite = "bookmarks:write"
)

var operationScopes = map[api.OperationName]string{
	api.ListTagsOperation:             ScopeBookmarksRead,
	api.ListBookmarksOperation:        ScopeBookmarksRead,
	api.GetBookmarkOperation:          ScopeBookmarksRead,
	api.ExportBookmarksOperation:      ScopeBookmarksRead,
	api.CreateBookmarkOperation:       ScopeBookmarksWrite,
	api.UpdateBookmarkOperation:       ScopeBookmarksWrite,
	api.UpdateBookmarkStatusOperation: ScopeBookmarksWrite,
	api.DeleteBookmarkOperation:       ScopeBookmarksWrite,
	api.RefreshBookmarkMetaOperation:  ScopeBookmarksWrite,
	api.ImportBookmarksOperation:      ScopeBookmarksWrite,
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

// WithAPITokenChecker enables Personal Access Token (Bearer) authentication.
func WithAPITokenChecker(checker APITokenChecker) SecurityHandlerOption {
	return func(s *SecurityHandler) {
		s.apiTokens = checker
	}
}

// SecurityHandler implements api.SecurityHandler's cookieAuth and bearerAuth
// schemes.
type SecurityHandler struct {
	tokens    *TokenService
	versions  TokenVersionChecker
	apiTokens APITokenChecker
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
	nextCtx := context.WithValue(ctx, userIDContextKey{}, claims.UserID)
	if claims.SessionID != uuid.Nil {
		nextCtx = context.WithValue(nextCtx, sessionIDContextKey{}, claims.SessionID)
	}
	return nextCtx, nil
}

// HandleBearerAuth implements api.SecurityHandler. When apiTokens is nil, it
// fails closed by returning an error. On valid token with missing scope it
// returns httpmw.ErrInsufficientScope so httpmw.NewErrorHandler responds 403.
func (s *SecurityHandler) HandleBearerAuth(ctx context.Context, operationName api.OperationName, t api.BearerAuth) (context.Context, error) {
	if s.apiTokens == nil {
		return ctx, errors.New("auth: api token authentication not configured")
	}
	requiredScope, ok := operationScopes[operationName]
	if !ok {
		return ctx, errors.New("auth: bearer auth not permitted for operation")
	}
	userID, err := s.apiTokens.AuthenticateAPIToken(ctx, t.Token, requiredScope)
	if err != nil {
		return ctx, err
	}
	return context.WithValue(ctx, userIDContextKey{}, userID), nil
}

// UserIDFromContext returns the authenticated user ID stashed into ctx by
// HandleCookieAuth or HandleBearerAuth, if any.
func UserIDFromContext(ctx context.Context) (uuid.UUID, bool) {
	userID, ok := ctx.Value(userIDContextKey{}).(uuid.UUID)
	return userID, ok
}

// SessionIDFromContext returns the authenticated session family ID stashed into
// ctx by HandleCookieAuth, if present.
func SessionIDFromContext(ctx context.Context) (uuid.UUID, bool) {
	sessionID, ok := ctx.Value(sessionIDContextKey{}).(uuid.UUID)
	return sessionID, ok
}
