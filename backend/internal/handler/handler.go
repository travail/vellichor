// Package handler implements the signup verification flow
// (signUp / verifyEmail / completeSignUp) described in spec/openapi.yaml.
package handler

import (
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/travail/vellichor/backend/internal/crypto"
	db "github.com/travail/vellichor/backend/internal/db/sqlc"
)

// Handler implements the signup-related operations of api.Handler.
type Handler struct {
	pool        *pgxpool.Pool
	queries     db.Querier
	emailCipher *crypto.EmailCipher
	jwtSecret   []byte
	jwtTTL      time.Duration
}

// New builds a Handler. jwtSecret and jwtTTL configure the provisional JWT
// issued by CompleteSignUp; the formal auth JWT design is tracked in Issue #4.
func New(pool *pgxpool.Pool, emailCipher *crypto.EmailCipher, jwtSecret []byte, jwtTTL time.Duration) *Handler {
	return &Handler{
		pool:        pool,
		queries:     db.New(pool),
		emailCipher: emailCipher,
		jwtSecret:   jwtSecret,
		jwtTTL:      jwtTTL,
	}
}
