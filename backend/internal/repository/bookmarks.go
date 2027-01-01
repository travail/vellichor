package repository

import (
	"context"

	"github.com/google/uuid"

	db "github.com/travail/vellichor/backend/internal/db/sqlc"
)

// BookmarkRepository defines the persistence operations required by the
// bookmark service.
type BookmarkRepository interface {
	GetOrCreatePage(ctx context.Context, arg db.GetOrCreatePageParams) (db.Page, error)
	RequestPageMetaRefresh(ctx context.Context, arg db.RequestPageMetaRefreshParams) (db.Page, error)
	CreateBookmark(ctx context.Context, arg db.CreateBookmarkParams) (db.Bookmark, error)
	GetBookmarkIDByUserIDAndPageID(ctx context.Context, arg db.GetBookmarkIDByUserIDAndPageIDParams) (uuid.UUID, error)
	GetBookmarkIDByUserIDAndURLs(ctx context.Context, arg db.GetBookmarkIDByUserIDAndURLsParams) (uuid.UUID, error)
	GetBookmarkWithPageByIDAndUserID(ctx context.Context, arg db.GetBookmarkWithPageByIDAndUserIDParams) (db.GetBookmarkWithPageByIDAndUserIDRow, error)
	GetBookmarkWithPageByIDAndUserIDForUpdate(ctx context.Context, arg db.GetBookmarkWithPageByIDAndUserIDForUpdateParams) (db.GetBookmarkWithPageByIDAndUserIDForUpdateRow, error)
	UpdateBookmarkRateNoteAndVisibility(ctx context.Context, arg db.UpdateBookmarkRateNoteAndVisibilityParams) (pgxTimestamptz, error)
	UpdateBookmarkStatus(ctx context.Context, arg db.UpdateBookmarkStatusParams) (db.UpdateBookmarkStatusRow, error)
	DeleteBookmarkByIDAndUserID(ctx context.Context, arg db.DeleteBookmarkByIDAndUserIDParams) (int64, error)
	BulkUpdateBookmarkVisibility(ctx context.Context, arg db.BulkUpdateBookmarkVisibilityParams) (int64, error)
	BulkDeleteBookmarks(ctx context.Context, arg db.BulkDeleteBookmarksParams) (int64, error)
	CountBookmarksByUserID(ctx context.Context, arg db.CountBookmarksByUserIDParams) (int64, error)
	ListBookmarksWithPageByUserID(ctx context.Context, arg db.ListBookmarksWithPageByUserIDParams) ([]db.ListBookmarksWithPageByUserIDRow, error)
	CountPublicBookmarksByUserID(ctx context.Context, userID uuid.UUID) (int64, error)
	ListPublicBookmarksWithPageByUserID(ctx context.Context, arg db.ListPublicBookmarksWithPageByUserIDParams) ([]db.ListPublicBookmarksWithPageByUserIDRow, error)
	ListFirstBookmarksForExportByUserID(ctx context.Context, arg db.ListFirstBookmarksForExportByUserIDParams) ([]db.ListFirstBookmarksForExportByUserIDRow, error)
	ListNextBookmarksForExportByUserID(ctx context.Context, arg db.ListNextBookmarksForExportByUserIDParams) ([]db.ListNextBookmarksForExportByUserIDRow, error)
	GetTagsByBookmarkID(ctx context.Context, bookmarkID uuid.UUID) ([]db.Tag, error)
	GetTagsByBookmarkIDs(ctx context.Context, bookmarkIds []uuid.UUID) ([]db.GetTagsByBookmarkIDsRow, error)
	GetOrCreateTag(ctx context.Context, arg db.GetOrCreateTagParams) (db.Tag, error)
	GetOrCreateTags(ctx context.Context, arg db.GetOrCreateTagsParams) ([]db.GetOrCreateTagsRow, error)
	CreateBookmarkTag(ctx context.Context, arg db.CreateBookmarkTagParams) error
	CreateBookmarkTags(ctx context.Context, arg db.CreateBookmarkTagsParams) error
	DeleteBookmarkTag(ctx context.Context, arg db.DeleteBookmarkTagParams) error
	DeleteBookmarkTags(ctx context.Context, arg db.DeleteBookmarkTagsParams) error
	GetUserByName(ctx context.Context, name string) (db.User, error)
	WithinTx(ctx context.Context, fn func(q db.Querier) error) error
}

var _ BookmarkRepository = (*Store)(nil)
