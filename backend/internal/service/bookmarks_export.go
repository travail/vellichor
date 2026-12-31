package service

import (
	"context"
	"encoding/csv"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/travail/vellichor/backend/internal/bookmarkhtml"
	db "github.com/travail/vellichor/backend/internal/db/sqlc"
)

const defaultExportPageSize int32 = 500

// ExportFormat selects the output format for bookmark exports.
type ExportFormat string

const (
	ExportFormatHTML ExportFormat = "html"
	ExportFormatJSON ExportFormat = "json"
	ExportFormatCSV  ExportFormat = "csv"
)

// ExportEntry represents a single bookmark in a JSON export.
type ExportEntry struct {
	URL               string    `json:"url"`
	Title             *string   `json:"title"`
	Description       *string   `json:"description"`
	CustomTitle       *string   `json:"customTitle"`
	CustomDescription *string   `json:"customDescription"`
	Note              *string   `json:"note"`
	Rate              *int      `json:"rate"`
	IsPublic          bool      `json:"isPublic"`
	Tags              []string  `json:"tags"`
	CreatedAt         time.Time `json:"createdAt"`
	UpdatedAt         time.Time `json:"updatedAt"`
}

// ExportDocument is the top-level JSON export payload (version 1).
type ExportDocument struct {
	Version    int           `json:"version"`
	ExportedAt time.Time     `json:"exportedAt"`
	Bookmarks  []ExportEntry `json:"bookmarks"`
}

type exportRow struct {
	bookmarkID         uuid.UUID
	rate               pgtype.Int2
	note               pgtype.Text
	customTitle        pgtype.Text
	customDescription  pgtype.Text
	isPublic           bool
	bookmarkCreatedAt  pgtype.Timestamptz
	bookmarkUpdatedAt  pgtype.Timestamptz
	pageURL            string
	rawPageTitle       pgtype.Text
	rawPageDescription pgtype.Text
	pageTitle          pgtype.Text
	pageDescription    pgtype.Text
}

func firstExportRows(rows []db.ListFirstBookmarksForExportByUserIDRow) []exportRow {
	out := make([]exportRow, len(rows))
	for i, r := range rows {
		out[i] = exportRow{
			bookmarkID:         r.BookmarkID,
			rate:               r.Rate,
			note:               r.Note,
			customTitle:        r.CustomTitle,
			customDescription:  r.CustomDescription,
			isPublic:           r.IsPublic,
			bookmarkCreatedAt:  r.BookmarkCreatedAt,
			bookmarkUpdatedAt:  r.BookmarkUpdatedAt,
			pageURL:            r.PageUrl,
			rawPageTitle:       r.RawPageTitle,
			rawPageDescription: r.RawPageDescription,
			pageTitle:          r.PageTitle,
			pageDescription:    r.PageDescription,
		}
	}
	return out
}

func nextExportRows(rows []db.ListNextBookmarksForExportByUserIDRow) []exportRow {
	out := make([]exportRow, len(rows))
	for i, r := range rows {
		out[i] = exportRow{
			bookmarkID:         r.BookmarkID,
			rate:               r.Rate,
			note:               r.Note,
			customTitle:        r.CustomTitle,
			customDescription:  r.CustomDescription,
			isPublic:           r.IsPublic,
			bookmarkCreatedAt:  r.BookmarkCreatedAt,
			bookmarkUpdatedAt:  r.BookmarkUpdatedAt,
			pageURL:            r.PageUrl,
			rawPageTitle:       r.RawPageTitle,
			rawPageDescription: r.RawPageDescription,
			pageTitle:          r.PageTitle,
			pageDescription:    r.PageDescription,
		}
	}
	return out
}

// Export streams all bookmarks of userID as a Netscape bookmark HTML document.
// The first page (and its tags) is fetched synchronously so initial DB errors
// are returned before HTTP 200 headers are sent. Subsequent pages are streamed
// over an io.Pipe. Callers must close the returned reader.
func (s *BookmarkService) Export(ctx context.Context, userID uuid.UUID) (io.ReadCloser, error) {
	return s.ExportStream(ctx, userID, ExportFormatHTML)
}

// ExportStream streams all bookmarks of userID in HTML or CSV format.
func (s *BookmarkService) ExportStream(ctx context.Context, userID uuid.UUID, format ExportFormat) (io.ReadCloser, error) {
	return s.exportStreamWithPageSize(ctx, userID, format, defaultExportPageSize)
}

func (s *BookmarkService) exportWithPageSize(ctx context.Context, userID uuid.UUID, pageSize int32) (io.ReadCloser, error) {
	return s.exportStreamWithPageSize(ctx, userID, ExportFormatHTML, pageSize)
}

func (s *BookmarkService) exportStreamWithPageSize(ctx context.Context, userID uuid.UUID, format ExportFormat, pageSize int32) (io.ReadCloser, error) {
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
		var writeErr error
		switch format {
		case ExportFormatCSV:
			writeErr = s.writeExportCSVPages(ctx, pw, userID, pageSize, rows, tagsByBookmark)
		default:
			writeErr = s.writeExportPages(ctx, pw, userID, pageSize, rows, tagsByBookmark)
		}
		_ = pw.CloseWithError(writeErr)
	}()
	return pr, nil
}

// ExportJSON loads every bookmark of userID and returns a version 1 ExportDocument.
// When the user has no bookmarks, Bookmarks is a non-nil empty slice so JSON encodes [].
func (s *BookmarkService) ExportJSON(ctx context.Context, userID uuid.UUID) (ExportDocument, error) {
	return s.exportJSONWithPageSize(ctx, userID, defaultExportPageSize)
}

func (s *BookmarkService) exportJSONWithPageSize(ctx context.Context, userID uuid.UUID, pageSize int32) (ExportDocument, error) {
	doc := ExportDocument{
		Version:    1,
		ExportedAt: time.Now().UTC(),
		Bookmarks:  []ExportEntry{},
	}

	rowsRaw, err := s.repo.ListFirstBookmarksForExportByUserID(ctx, db.ListFirstBookmarksForExportByUserIDParams{
		UserID:   userID,
		PageSize: pageSize,
	})
	if err != nil {
		return ExportDocument{}, err
	}
	rows := firstExportRows(rowsRaw)

	for len(rows) > 0 {
		tagsByBookmark, err := s.exportTagsForPage(ctx, rows)
		if err != nil {
			return ExportDocument{}, err
		}
		for _, r := range rows {
			tags := make([]string, 0, len(tagsByBookmark[r.bookmarkID]))
			for _, tag := range tagsByBookmark[r.bookmarkID] {
				tags = append(tags, tag.Name)
			}
			var rate *int
			if r.rate.Valid {
				v := int(r.rate.Int16)
				rate = &v
			}
			doc.Bookmarks = append(doc.Bookmarks, ExportEntry{
				URL:               r.pageURL,
				Title:             textPtr(r.rawPageTitle),
				Description:       textPtr(r.rawPageDescription),
				CustomTitle:       textPtr(r.customTitle),
				CustomDescription: textPtr(r.customDescription),
				Note:              textPtr(r.note),
				Rate:              rate,
				IsPublic:          r.isPublic,
				Tags:              tags,
				CreatedAt:         r.bookmarkCreatedAt.Time.UTC(),
				UpdatedAt:         r.bookmarkUpdatedAt.Time.UTC(),
			})
		}

		if len(rows) < int(pageSize) {
			break
		}
		if err := ctx.Err(); err != nil {
			return ExportDocument{}, err
		}

		last := rows[len(rows)-1]
		nextRaw, err := s.repo.ListNextBookmarksForExportByUserID(ctx, db.ListNextBookmarksForExportByUserIDParams{
			UserID:         userID,
			AfterCreatedAt: last.bookmarkCreatedAt,
			AfterID:        last.bookmarkID,
			PageSize:       pageSize,
		})
		if err != nil {
			return ExportDocument{}, err
		}
		rows = nextExportRows(nextRaw)
	}

	return doc, nil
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

var csvExportHeader = []string{
	"url",
	"title",
	"description",
	"custom_title",
	"custom_description",
	"note",
	"rate",
	"is_public",
	"tags",
	"created_at",
	"updated_at",
}

// csvTags normalizes tag names for comma-separated CSV output using the same
// comma-to-space replacement and deduplication rule as Netscape HTML TAGS.
func csvTags(tags []Tag) string {
	seen := make(map[string]struct{}, len(tags))
	out := make([]string, 0, len(tags))
	for _, tag := range tags {
		name := strings.TrimSpace(strings.ReplaceAll(tag.Name, ",", " "))
		if name == "" {
			continue
		}
		if _, dup := seen[name]; dup {
			continue
		}
		seen[name] = struct{}{}
		out = append(out, name)
	}
	return strings.Join(out, ",")
}

func (s *BookmarkService) writeExportCSVPages(
	ctx context.Context,
	w io.Writer,
	userID uuid.UUID,
	pageSize int32,
	rows []exportRow,
	tagsByBookmark map[uuid.UUID][]Tag,
) error {
	cw := csv.NewWriter(w)
	if err := cw.Write(csvExportHeader); err != nil {
		return err
	}

	for len(rows) > 0 {
		for _, r := range rows {
			rateStr := ""
			if r.rate.Valid {
				rateStr = strconv.Itoa(int(r.rate.Int16))
			}
			record := []string{
				r.pageURL,
				r.rawPageTitle.String,
				r.rawPageDescription.String,
				r.customTitle.String,
				r.customDescription.String,
				r.note.String,
				rateStr,
				strconv.FormatBool(r.isPublic),
				csvTags(tagsByBookmark[r.bookmarkID]),
				r.bookmarkCreatedAt.Time.UTC().Format(time.RFC3339),
				r.bookmarkUpdatedAt.Time.UTC().Format(time.RFC3339),
			}
			if err := cw.Write(record); err != nil {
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

	cw.Flush()
	return cw.Error()
}
