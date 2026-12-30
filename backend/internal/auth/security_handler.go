package auth

import (
	"context"

	"github.com/google/uuid"

	"github.com/travail/vellichor/backend/internal/api"
)

// userIDContextKey is the context key under which the authenticated user ID
// is stored, mirroring the unexported-key style ogen itself uses.
type userIDContextKey struct{}

// SecurityHandler implements api.SecurityHandler's cookieAuth scheme by
// validating JWTs carried in the vellichor_access HttpOnly cookie.
type SecurityHandler struct {
	tokens *TokenService
}

// NewSecurityHandler builds a SecurityHandler backed by tokens.
func NewSecurityHandler(tokens *TokenService) *SecurityHandler {
	return &SecurityHandler{tokens: tokens}
}

// HandleCookieAuth implements api.SecurityHandler. On success, the
// authenticated user ID is stashed into the returned context, retrievable via
// UserIDFromContext. On failure, the returned error causes ogen to respond
// with 401 (ogenerrors.SecurityError).
func (s *SecurityHandler) HandleCookieAuth(ctx context.Context, _ api.OperationName, t api.CookieAuth) (context.Context, error) {
	userID, err := s.tokens.Parse(t.APIKey)
	if err != nil {
		return ctx, err
	}
	return context.WithValue(ctx, userIDContextKey{}, userID), nil
}

// UserIDFromContext returns the authenticated user ID stashed into ctx by
// HandleCookieAuth, if any.
func UserIDFromContext(ctx context.Context) (uuid.UUID, bool) {
	userID, ok := ctx.Value(userIDContextKey{}).(uuid.UUID)
	return userID, ok
}
