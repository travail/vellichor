package service

import (
	"context"
	"io"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/travail/vellichor/backend/internal/bookmarkhtml"
	db "github.com/travail/vellichor/backend/internal/db/sqlc"
)

const defaultExportPageSize int32 = 500

type exportRow struct {
	bookmarkID        uuid.UUID
	bookmarkCreatedAt pgtype.Timestamptz
	bookmarkUpdatedAt pgtype.Timestamptz
	pageURL           string
	pageTitle         pgtype.Text
	pageDescription   pgtype.Text
}

func firstExportRows(rows []db.ListFirstBookmarksForExportByUserIDRow) []exportRow {
	out := make([]exportRow, len(rows))
	for i, r := range rows {
		out[i] = exportRow{
			bookmarkID:        r.BookmarkID,
			bookmarkCreatedAt: r.BookmarkCreatedAt,
			bookmarkUpdatedAt: r.BookmarkUpdatedAt,
			pageURL:           r.PageUrl,
			pageTitle:         r.PageTitle,
			pageDescription:   r.PageDescription,
		}
	}
	return out
}

func nextExportRows(rows []db.ListNextBookmarksForExportByUserIDRow) []exportRow {
	out := make([]exportRow, len(rows))
	for i, r := range rows {
		out[i] = exportRow{
			bookmarkID:        r.BookmarkID,
			bookmarkCreatedAt: r.BookmarkCreatedAt,
			bookmarkUpdatedAt: r.BookmarkUpdatedAt,
			pageURL:           r.PageUrl,
			pageTitle:         r.PageTitle,
			pageDescription:   r.PageDescription,
		}
	}
	return out
}

// Export streams all bookmarks of userID as a Netscape bookmark HTML document.
// The first page (and its tags) is fetched synchronously so initial DB errors
// are returned before HTTP 200 headers are sent. Subsequent pages are streamed
// over an io.Pipe. Callers must close the returned reader.
func (s *BookmarkService) Export(ctx context.Context, userID uuid.UUID) (io.ReadCloser, error) {
	return s.exportWithPageSize(ctx, userID, defaultExportPageSize)
}

func (s *BookmarkService) exportWithPageSize(ctx context.Context, userID uuid.UUID, pageSize int32) (io.ReadCloser, error) {
	firstRaw, err := s.repo.ListFirstBookmarksForExportByUserID(ctx, db.ListFirstBookmarksForExportByUserIDParams{
		UserID:   userID,
		PageSize: pageSize,
	})
	if err != nil {
		return nil, err
	}
	rows := firstExportRows(firstRaw)

	var tagsByBookmark map[uuid.UUID][]Tag
	if len(rows) > 0 {
		tagsByBookmark, err = s.exportTagsForPage(ctx, rows)
		if err != nil {
			return nil, err
		}
	}

	pr, pw := io.Pipe()
	go func() {
		err := s.writeExportPages(ctx, pw, userID, pageSize, rows, tagsByBookmark)
		_ = pw.CloseWithError(err)
	}()
	return pr, nil
}

func (s *BookmarkService) exportTagsForPage(ctx context.Context, rows []exportRow) (map[uuid.UUID][]Tag, error) {
	ids := make([]uuid.UUID, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.bookmarkID)
	}
	return s.tagsByBookmarkIDs(ctx, ids)
}

func (s *BookmarkService) writeExportPages(
	ctx context.Context,
	w io.Writer,
	userID uuid.UUID,
	pageSize int32,
	rows []exportRow,
	tagsByBookmark map[uuid.UUID][]Tag,
) error {
	hw := bookmarkhtml.NewWriter(w)

	for len(rows) > 0 {
		for _, r := range rows {
			tags := make([]string, 0, len(tagsByBookmark[r.bookmarkID]))
			for _, tag := range tagsByBookmark[r.bookmarkID] {
				tags = append(tags, tag.Name)
			}
			if err := hw.WriteEntry(bookmarkhtml.Entry{
				URL:         r.pageURL,
				Title:       r.pageTitle.String,
				Description: r.pageDescription.String,
				Tags:        tags,
				AddedAt:     r.bookmarkCreatedAt.Time,
				ModifiedAt:  r.bookmarkUpdatedAt.Time,
			}); err != nil {
				return err
			}
		}

		if len(rows) < int(pageSize) {
			break
		}
		if err := ctx.Err(); err != nil {
			return err
		}

		last := rows[len(rows)-1]
		nextRaw, err := s.repo.ListNextBookmarksForExportByUserID(ctx, db.ListNextBookmarksForExportByUserIDParams{
			UserID:         userID,
			AfterCreatedAt: last.bookmarkCreatedAt,
			AfterID:        last.bookmarkID,
			PageSize:       pageSize,
		})
		if err != nil {
			return err
		}
		rows = nextExportRows(nextRaw)
		if len(rows) == 0 {
			break
		}
		tagsByBookmark, err = s.exportTagsForPage(ctx, rows)
		if err != nil {
			return err
		}
	}

	return hw.Close()
}
