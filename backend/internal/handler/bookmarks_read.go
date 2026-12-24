package handler

import (
	"context"
	"errors"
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

	limit, offset, ok := resolvePagination(params.Page, params.Limit)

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

	if !ok {
		return &api.BookmarkList{Items: []api.Bookmark{}, Total: int(total)}, nil
	}

	rows, err := h.queries.ListBookmarksWithPageByUserID(ctx, db.ListBookmarksWithPageByUserIDParams{
		UserID:    userID,
		Q:         filter.q,
		Tag:       filter.tag,
		MinRate:   filter.minRate,
		RowLimit:  limit,
		RowOffset: offset,
	})
	if err != nil {
		return nil, err
	}
	return h.buildBookmarkList(ctx, total, rows)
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
