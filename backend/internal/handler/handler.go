// Package handler implements the signup verification flow
// (signUp / verifyEmail / completeSignUp) described in spec/openapi.yaml.
package handler

import (
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/travail/vellichor/backend/internal/api"
	"github.com/travail/vellichor/backend/internal/auth"
	"github.com/travail/vellichor/backend/internal/crypto"
	db "github.com/travail/vellichor/backend/internal/db/sqlc"
)

// Handler implements the signup-related operations of api.Handler.
// Operations outside the signup flow are not yet implemented and fall back
// to api.UnimplementedHandler, which responds 501 Not Implemented.
type Handler struct {
	api.UnimplementedHandler

	pool        *pgxpool.Pool
	queries     db.Querier
	emailCipher *crypto.EmailCipher
	tokens      *auth.TokenService
}

// New builds a Handler. tokens issues the JWT returned by CompleteSignUp.
func New(pool *pgxpool.Pool, emailCipher *crypto.EmailCipher, tokens *auth.TokenService) *Handler {
	return &Handler{
		pool:        pool,
		queries:     db.New(pool),
		emailCipher: emailCipher,
		tokens:      tokens,
	}
}
