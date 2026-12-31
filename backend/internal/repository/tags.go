package repository

import (
	"context"

	db "github.com/travail/vellichor/backend/internal/db/sqlc"
)

// TagRepository defines the persistence operations required by the tag service.
type TagRepository interface {
	ListTagsByUserID(ctx context.Context, arg db.ListTagsByUserIDParams) ([]db.Tag, error)
	ListManagedTagsByUserIDByName(ctx context.Context, arg db.ListManagedTagsByUserIDByNameParams) ([]db.ListManagedTagsByUserIDByNameRow, error)
	ListManagedTagsByUserIDByCount(ctx context.Context, arg db.ListManagedTagsByUserIDByCountParams) ([]db.ListManagedTagsByUserIDByCountRow, error)
	WithinTx(ctx context.Context, fn func(q db.Querier) error) error
}

var _ TagRepository = (*Store)(nil)
