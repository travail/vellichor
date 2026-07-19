package auth

import (
	"context"

	"github.com/google/uuid"

	"github.com/travail/vellichor/backend/internal/api"
)

// userIDContextKey is the context key under which the authenticated user ID
// is stored, mirroring the unexported-key style ogen itself uses.
type userIDContextKey struct{}

// SecurityHandler implements api.SecurityHandler's bearerAuth scheme by
// validating JWTs issued by TokenService.
type SecurityHandler struct {
	tokens *TokenService
}

// NewSecurityHandler builds a SecurityHandler backed by tokens.
func NewSecurityHandler(tokens *TokenService) *SecurityHandler {
	return &SecurityHandler{tokens: tokens}
}

// HandleBearerAuth implements api.SecurityHandler. The spec declares no
// scopes for bearerAuth, so operationName and t.Roles are unused: this
// authenticates the request but performs no authorization. On success, the
// authenticated user ID is stashed into the returned context, retrievable via
// UserIDFromContext. On failure, the returned error causes ogen to respond
// with 401 (ogenerrors.SecurityError).
func (s *SecurityHandler) HandleBearerAuth(ctx context.Context, _ api.OperationName, t api.BearerAuth) (context.Context, error) {
	userID, err := s.tokens.Parse(t.Token)
	if err != nil {
		return ctx, err
	}
	return context.WithValue(ctx, userIDContextKey{}, userID), nil
}

// UserIDFromContext returns the authenticated user ID stashed into ctx by
// HandleBearerAuth, if any.
func UserIDFromContext(ctx context.Context) (uuid.UUID, bool) {
	userID, ok := ctx.Value(userIDContextKey{}).(uuid.UUID)
	return userID, ok
}
