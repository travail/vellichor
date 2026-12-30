package repository

import (
	"context"

	"github.com/google/uuid"

	db "github.com/travail/vellichor/backend/internal/db/sqlc"
)

// AuthRepository defines the persistence operations required by the
// authentication service.
type AuthRepository interface {
	UserRepository
	CreateVerificationToken(ctx context.Context, arg db.CreateVerificationTokenParams) (db.VerificationToken, error)
	GetVerificationTokenByHash(ctx context.Context, tokenHash string) (db.VerificationToken, error)
	DeleteVerificationToken(ctx context.Context, id uuid.UUID) (int64, error)
	CreateRefreshToken(ctx context.Context, arg db.CreateRefreshTokenParams) (db.RefreshToken, error)
	GetRefreshTokenByHashForUpdate(ctx context.Context, tokenHash string) (db.RefreshToken, error)
	ConsumeRefreshToken(ctx context.Context, id uuid.UUID) (int64, error)
	RevokeRefreshTokenFamily(ctx context.Context, familyID uuid.UUID) error
	CreateOAuthState(ctx context.Context, arg db.CreateOAuthStateParams) error
	ConsumeOAuthState(ctx context.Context, nonceHash string) (string, error)
	WithinTx(ctx context.Context, fn func(q db.Querier) error) error
}

var _ AuthRepository = (*Store)(nil)
