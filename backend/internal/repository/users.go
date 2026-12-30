package repository

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	db "github.com/travail/vellichor/backend/internal/db/sqlc"
)

type pgxTimestamptz = pgtype.Timestamptz

// UserRepository defines the user lookup and creation operations.
type UserRepository interface {
	GetUserByID(ctx context.Context, id uuid.UUID) (db.User, error)
	GetUserByEmail(ctx context.Context, email string) (db.User, error)
	GetUserByGoogleSub(ctx context.Context, googleSub pgtype.Text) (db.User, error)
	GetUserByName(ctx context.Context, name string) (db.User, error)
	LinkGoogleSub(ctx context.Context, arg db.LinkGoogleSubParams) (db.User, error)
	CreateUser(ctx context.Context, arg db.CreateUserParams) (db.User, error)
}

var _ UserRepository = (*Store)(nil)
