package repository

import (
	"context"

	db "github.com/travail/vellichor/backend/internal/db/sqlc"
)

// TagRepository defines the persistence operations required by the tag service.
type TagRepository interface {
	ListTagsByUserID(ctx context.Context, arg db.ListTagsByUserIDParams) ([]db.Tag, error)
}

var _ TagRepository = (*Store)(nil)
