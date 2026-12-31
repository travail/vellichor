package repository

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	db "github.com/travail/vellichor/backend/internal/db/sqlc"
)

type pgxTimestamptz = pgtype.Timestamptz

// UserRepository defines the user lookup, creation, update, and deletion operations.
type UserRepository interface {
	GetUserByID(ctx context.Context, id uuid.UUID) (db.User, error)
	GetUserTokenVersion(ctx context.Context, id uuid.UUID) (int32, error)
	IncrementUserTokenVersion(ctx context.Context, id uuid.UUID) error
	GetUserByEmail(ctx context.Context, email string) (db.User, error)
	GetUserByGoogleSub(ctx context.Context, googleSub pgtype.Text) (db.User, error)
	GetUserByName(ctx context.Context, name string) (db.User, error)
	LinkGoogleSub(ctx context.Context, arg db.LinkGoogleSubParams) (db.User, error)
	CreateUser(ctx context.Context, arg db.CreateUserParams) (db.User, error)
	UpdateUserName(ctx context.Context, arg db.UpdateUserNameParams) (db.User, error)
	UpdateUserEmail(ctx context.Context, arg db.UpdateUserEmailParams) (db.User, error)
	UpdateUserPassword(ctx context.Context, arg db.UpdateUserPasswordParams) (db.User, error)
	DeleteUser(ctx context.Context, id uuid.UUID) (int64, error)
}

var _ UserRepository = (*Store)(nil)
