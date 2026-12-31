package repository

import (
	"context"

	"github.com/google/uuid"

	db "github.com/travail/vellichor/backend/internal/db/sqlc"
)

// BookmarkRepository defines the persistence operations required by the
// bookmark service.
type BookmarkRepository interface {
	GetPageByURL(ctx context.Context, url string) (db.Page, error)
	GetOrCreatePage(ctx context.Context, arg db.GetOrCreatePageParams) (db.Page, error)
	UpdatePageMetaIfEmpty(ctx context.Context, arg db.UpdatePageMetaIfEmptyParams) (db.Page, error)
	RequestPageMetaRefresh(ctx context.Context, arg db.RequestPageMetaRefreshParams) (db.Page, error)
	CreateBookmark(ctx context.Context, arg db.CreateBookmarkParams) (db.Bookmark, error)
	GetBookmarkWithPageByIDAndUserID(ctx context.Context, arg db.GetBookmarkWithPageByIDAndUserIDParams) (db.GetBookmarkWithPageByIDAndUserIDRow, error)
	GetBookmarkWithPageByIDAndUserIDForUpdate(ctx context.Context, arg db.GetBookmarkWithPageByIDAndUserIDForUpdateParams) (db.GetBookmarkWithPageByIDAndUserIDForUpdateRow, error)
	UpdateBookmarkRateNoteAndVisibility(ctx context.Context, arg db.UpdateBookmarkRateNoteAndVisibilityParams) (pgxTimestamptz, error)
	DeleteBookmarkByIDAndUserID(ctx context.Context, arg db.DeleteBookmarkByIDAndUserIDParams) error
	CountBookmarksByUserID(ctx context.Context, arg db.CountBookmarksByUserIDParams) (int64, error)
	ListBookmarksWithPageByUserID(ctx context.Context, arg db.ListBookmarksWithPageByUserIDParams) ([]db.ListBookmarksWithPageByUserIDRow, error)
	CountPublicBookmarksByUserID(ctx context.Context, userID uuid.UUID) (int64, error)
	ListPublicBookmarksWithPageByUserID(ctx context.Context, arg db.ListPublicBookmarksWithPageByUserIDParams) ([]db.ListPublicBookmarksWithPageByUserIDRow, error)
	ListAllBookmarksWithPageByUserID(ctx context.Context, userID uuid.UUID) ([]db.ListAllBookmarksWithPageByUserIDRow, error)
	GetTagsByBookmarkID(ctx context.Context, bookmarkID uuid.UUID) ([]db.Tag, error)
	GetTagsByBookmarkIDs(ctx context.Context, bookmarkIds []uuid.UUID) ([]db.GetTagsByBookmarkIDsRow, error)
	GetOrCreateTag(ctx context.Context, arg db.GetOrCreateTagParams) (db.Tag, error)
	CreateBookmarkTag(ctx context.Context, arg db.CreateBookmarkTagParams) error
	DeleteBookmarkTag(ctx context.Context, arg db.DeleteBookmarkTagParams) error
	GetUserByName(ctx context.Context, name string) (db.User, error)
	WithinTx(ctx context.Context, fn func(q db.Querier) error) error
}

var _ BookmarkRepository = (*Store)(nil)
