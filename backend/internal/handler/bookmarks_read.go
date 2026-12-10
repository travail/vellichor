package handler

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/travail/vellichor/backend/internal/api"
	"github.com/travail/vellichor/backend/internal/auth"
	db "github.com/travail/vellichor/backend/internal/db/sqlc"
)

// bookmarkRow is the common shape of the joined bookmark + page rows returned
// by the list and detail queries.
type bookmarkRow struct {
	bookmarkID uuid.UUID
	rate       pgtype.Int2
	note       pgtype.Text
	isPublic   bool
	createdAt  pgtype.Timestamptz
	updatedAt  pgtype.Timestamptz
	page       db.Page
}

// likeEscaper escapes the characters that are special in a LIKE pattern, so
// that a search term matches literally. A single pass is required: escaping
// the backslash in a separate step would also escape the ones added for % and _.
var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// bookmarkFilter holds the optional list filters in the form the queries take;
// an invalid pgtype value means the filter is not applied.
type bookmarkFilter struct {
	q       pgtype.Text // LIKE pattern body (already escaped)
	tag     pgtype.Text
	minRate pgtype.Int2
}

// newBookmarkFilter validates and normalizes the q, tag and rate parameters.
// Leading and trailing whitespace is dropped and a blank value is the same as
// omitting the parameter. Values Postgres cannot take as text (invalid UTF-8,
// NUL) are rejected, or they would surface as a 500. tag is matched against
// stored names, so it follows the same rule as normalizeTagNames and also
// rejects control characters; q is a search term that is never stored, so tabs
// and newlines in it are fine. The ranges of rate and the lengths of q and tag
// are enforced by the generated request validation.
func newBookmarkFilter(params api.ListBookmarksParams) (bookmarkFilter, error) {
	var f bookmarkFilter

	if q := strings.TrimSpace(params.Q.Or("")); q != "" {
		if !utf8.ValidString(q) || strings.ContainsRune(q, 0) {
			return f, errors.New("q must be valid UTF-8 without NUL characters")
		}
		f.q = pgtype.Text{String: likeEscaper.Replace(q), Valid: true}
	}
	if tag := strings.TrimSpace(params.Tag.Or("")); tag != "" {
		if !utf8.ValidString(tag) || strings.IndexFunc(tag, unicode.IsControl) >= 0 {
			return f, errors.New("tag must be valid UTF-8 without control characters")
		}
		f.tag = pgtype.Text{String: tag, Valid: true}
	}
	if params.Rate.IsSet() {
		f.minRate = pgtype.Int2{Int16: int16(params.Rate.Value), Valid: true}
	}
	return f, nil
}

// ListBookmarks returns one page of the authenticated user's bookmarks, newest
// first, with their pages and tags, optionally filtered by keyword (q), tag and
// minimum rate. The filters are combined with AND and total counts the
// filtered bookmarks. Tags of all bookmarks on the page are loaded with a
// single query. The 401 response for an unauthenticated request is produced by
// the security layer before this handler runs.
func (h *Handler) ListBookmarks(ctx context.Context, params api.ListBookmarksParams) (api.ListBookmarksRes, error) {
	userID, ok := auth.UserIDFromContext(ctx)
	if !ok {
		return nil, errors.New("handler: authenticated user ID missing from context")
	}

	// The spec defaults and bounds (page >= 1, 1 <= limit <= 100) are enforced
	// by the generated request validation.
	page := int64(params.Page.Or(1))
	limit := int64(params.Limit.Or(20))

	filter, err := newBookmarkFilter(params)
	if err != nil {
		return &api.ListBookmarksBadRequest{Message: err.Error()}, nil
	}

	total, err := h.queries.CountBookmarksByUserID(ctx, db.CountBookmarksByUserIDParams{
		UserID:  userID,
		Q:       filter.q,
		Tag:     filter.tag,
		MinRate: filter.minRate,
	})
	if err != nil {
		return nil, err
	}

	res := &api.BookmarkList{Items: []api.Bookmark{}, Total: int(total)}

	// offset = (page-1)*limit must fit in int32, the query parameter type. An
	// offset beyond it can never match a row, so answer an empty page. Compare
	// by dividing so that a huge page cannot overflow int64 before the check.
	if page-1 > math.MaxInt32/limit {
		return res, nil
	}
	offset := (page - 1) * limit

	rows, err := h.queries.ListBookmarksWithPageByUserID(ctx, db.ListBookmarksWithPageByUserIDParams{
		UserID:    userID,
		Q:         filter.q,
		Tag:       filter.tag,
		MinRate:   filter.minRate,
		RowLimit:  int32(limit),
		RowOffset: int32(offset),
	})
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return res, nil
	}

	ids := make([]uuid.UUID, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.BookmarkID)
	}
	tagsByBookmark, err := h.tagsByBookmarkIDs(ctx, ids)
	if err != nil {
		return nil, err
	}

	for _, r := range rows {
		item, err := rowToAPI(r, tagsByBookmark[r.BookmarkID])
		if err != nil {
			return nil, err
		}
		res.Items = append(res.Items, item)
	}
	return res, nil
}

// GetBookmark returns one bookmark of the authenticated user. A bookmark that
// does not exist and one that belongs to another user are indistinguishable:
// both respond 404.
func (h *Handler) GetBookmark(ctx context.Context, params api.GetBookmarkParams) (api.GetBookmarkRes, error) {
	userID, ok := auth.UserIDFromContext(ctx)
	if !ok {
		return nil, errors.New("handler: authenticated user ID missing from context")
	}

	r, err := h.queries.GetBookmarkWithPageByIDAndUserID(ctx, db.GetBookmarkWithPageByIDAndUserIDParams{
		ID:     params.ID,
		UserID: userID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return &api.GetBookmarkNotFound{Message: "bookmark not found"}, nil
		}
		return nil, err
	}

	tagsByBookmark, err := h.tagsByBookmarkIDs(ctx, []uuid.UUID{r.BookmarkID})
	if err != nil {
		return nil, err
	}
	// The detail row has the same columns as the list row, so it converts
	// directly. If the queries ever diverge, this stops compiling.
	item, err := rowToAPI(db.ListBookmarksWithPageByUserIDRow(r), tagsByBookmark[r.BookmarkID])
	if err != nil {
		return nil, err
	}
	return &item, nil
}

func rowToAPI(r db.ListBookmarksWithPageByUserIDRow, tags []api.Tag) (api.Bookmark, error) {
	return bookmarkToAPI(bookmarkRow{
		bookmarkID: r.BookmarkID,
		rate:       r.Rate,
		note:       r.Note,
		isPublic:   r.IsPublic,
		createdAt:  r.BookmarkCreatedAt,
		updatedAt:  r.BookmarkUpdatedAt,
		page: db.Page{
			ID:          r.PageID,
			Url:         r.PageUrl,
			Title:       r.PageTitle,
			Description: r.PageDescription,
			FaviconUrl:  r.PageFaviconUrl,
		},
	}, tags)
}

// tagsByBookmarkIDs loads the tags of all given bookmarks in one query and
// groups them by bookmark, each group ordered by tag name.
func (h *Handler) tagsByBookmarkIDs(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID][]api.Tag, error) {
	rows, err := h.queries.GetTagsByBookmarkIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID][]api.Tag, len(ids))
	for _, r := range rows {
		out[r.BookmarkID] = append(out[r.BookmarkID], api.Tag{
			ID:        r.ID,
			Name:      r.Name,
			CreatedAt: r.CreatedAt.Time,
			UpdatedAt: r.UpdatedAt.Time,
		})
	}
	return out, nil
}

func bookmarkToAPI(r bookmarkRow, tags []api.Tag) (api.Bookmark, error) {
	pageURL, err := url.Parse(r.page.Url)
	if err != nil {
		return api.Bookmark{}, fmt.Errorf("handler: stored page URL %q is invalid: %w", r.page.Url, err)
	}
	if tags == nil {
		tags = []api.Tag{}
	}
	res := api.Bookmark{
		ID:        r.bookmarkID,
		Page:      pageToAPI(r.page, *pageURL),
		Tags:      tags,
		IsPublic:  r.isPublic,
		CreatedAt: r.createdAt.Time,
		UpdatedAt: r.updatedAt.Time,
	}
	if r.rate.Valid {
		res.Rate = api.NewOptNilInt(int(r.rate.Int16))
	} else {
		res.Rate.SetToNull()
	}
	res.Note = optNilString(r.note)
	return res, nil
}
