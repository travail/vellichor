package handler

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/url"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/travail/vellichor/backend/internal/api"
	db "github.com/travail/vellichor/backend/internal/db/sqlc"
)

// maxTagNameLength is the length limit of tags.name (VARCHAR(100)), counted
// in runes.
const maxTagNameLength = 100

// maxNoteLength is the length limit of bookmarks.note, counted in runes. The
// spec's maxLength and the column's CHECK constraint use the same limit; the
// generated request validation answers 400 before a handler runs.
const maxNoteLength = 2000

// maxURLLength is the byte length limit of pages.url. PostgreSQL's B-tree
// index on pages(url) rejects entries exceeding ~2704 bytes, and ogen ignores
// maxLength on format: uri fields, so the handler enforces this limit.
const maxURLLength = 2048

// maxTagsPerBookmark is the maximum number of tags allowed on a bookmark.
const maxTagsPerBookmark = 50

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

// parsedBookmarkInput holds the normalized fields shared by CreateBookmark and
// UpdateBookmark.
type parsedBookmarkInput struct {
	tagNames []string
	note     pgtype.Text
	rate     pgtype.Int2
}

// parseBookmarkInput validates and normalizes the tags, note and rate fields
// of a bookmark write request.
func parseBookmarkInput(req *api.BookmarkInput) (parsedBookmarkInput, error) {
	if len(req.URL.String()) > maxURLLength {
		return parsedBookmarkInput{}, fmt.Errorf("url must be at most %d bytes", maxURLLength)
	}

	// ogen leaves Tags nil when the request omits it (see backend/ogen.yml),
	// which normalizeTagNames treats as an empty list.
	tagNames, err := normalizeTagNames(req.Tags)
	if err != nil {
		return parsedBookmarkInput{}, err
	}

	note, err := normalizeNote(req.Note)
	if err != nil {
		return parsedBookmarkInput{}, err
	}

	var rate pgtype.Int2
	if req.Rate.IsSet() && !req.Rate.IsNull() {
		rate = pgtype.Int2{Int16: int16(req.Rate.Value), Valid: true}
	}

	return parsedBookmarkInput{
		tagNames: tagNames,
		note:     note,
		rate:     rate,
	}, nil
}

// addBookmarkTag creates the tag when missing, links it to the bookmark, and
// increments its bookmark count.
func addBookmarkTag(ctx context.Context, q *db.Queries, bookmarkID uuid.UUID, name string) error {
	tag, err := q.GetOrCreateTag(ctx, db.GetOrCreateTagParams{ID: uuid.New(), Name: name})
	if err != nil {
		return err
	}
	if err := q.CreateBookmarkTag(ctx, db.CreateBookmarkTagParams{BookmarkID: bookmarkID, TagID: tag.ID}); err != nil {
		return err
	}
	return q.IncrementTagBookmarkCount(ctx, tag.ID)
}

// resolvePagination resolves the 1-based page and limit parameters into a
// query limit and offset. ok is false when offset would overflow int32, in
// which case the caller should return an empty page. Compare by dividing so
// that a huge page cannot overflow int64 before the check.
func resolvePagination(pageParam, limitParam api.OptInt) (limit, offset int32, ok bool) {
	// The spec defaults and bounds (page >= 1, 1 <= limit <= 100) are enforced
	// by the generated request validation.
	page := int64(pageParam.Or(1))
	l := int64(limitParam.Or(20))
	if page-1 > math.MaxInt32/l {
		return 0, 0, false
	}
	return int32(l), int32((page - 1) * l), true
}

// buildBookmarkList wraps rows in a BookmarkList, loading tags for all rows in
// a single query.
func (h *Handler) buildBookmarkList(ctx context.Context, total int64, rows []db.ListBookmarksWithPageByUserIDRow) (*api.BookmarkList, error) {
	res := &api.BookmarkList{Items: []api.Bookmark{}, Total: int(total)}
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

// tagsByBookmarkIDs loads the tags of all given bookmarks in one query and
// groups them by bookmark, each group ordered by tag name.
func (h *Handler) tagsByBookmarkIDs(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID][]api.Tag, error) {
	rows, err := h.queries.GetTagsByBookmarkIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID][]api.Tag, len(ids))
	for _, r := range rows {
		out[r.BookmarkID] = append(out[r.BookmarkID], tagToAPI(db.Tag{
			ID:        r.ID,
			Name:      r.Name,
			CreatedAt: r.CreatedAt,
			UpdatedAt: r.UpdatedAt,
		}))
	}
	return out, nil
}

func tagToAPI(tag db.Tag) api.Tag {
	return api.Tag{
		ID:        tag.ID,
		Name:      tag.Name,
		CreatedAt: tag.CreatedAt.Time,
		UpdatedAt: tag.UpdatedAt.Time,
	}
}

func tagsToAPI(tags []db.Tag) []api.Tag {
	items := make([]api.Tag, 0, len(tags))
	for _, tag := range tags {
		items = append(items, tagToAPI(tag))
	}
	return items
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

// textOrNull maps the empty string to NULL, the way pages stores "not found".
func textOrNull(s string) pgtype.Text {
	return pgtype.Text{String: s, Valid: s != ""}
}

// pageToAPI converts a pages row. pageURL is the already parsed form of
// page.Url.
func pageToAPI(page db.Page, pageURL url.URL) api.Page {
	res := api.Page{ID: page.ID, URL: pageURL}
	res.Title = optNilString(page.Title)
	res.Description = optNilString(page.Description)
	if page.FaviconUrl.Valid {
		if u, err := url.Parse(page.FaviconUrl.String); err == nil {
			res.FaviconUrl = api.NewOptNilURI(*u)
			return res
		}
	}
	res.FaviconUrl.SetToNull()
	return res
}

func optNilString(t pgtype.Text) api.OptNilString {
	if !t.Valid {
		var o api.OptNilString
		o.SetToNull()
		return o
	}
	return api.NewOptNilString(t.String)
}

// normalizeNote converts the note of a request to the value stored in
// bookmarks.note. Surrounding whitespace is removed first; a note that is
// empty then, or was omitted or null, is NULL. It rejects control characters
// other than newline, carriage return and tab (Postgres rejects NUL in text,
// which would otherwise surface as a 500) and, as a safety net behind the
// generated validation, a note longer than maxNoteLength runes.
func normalizeNote(note api.OptNilString) (pgtype.Text, error) {
	if !note.IsSet() || note.IsNull() {
		return pgtype.Text{}, nil
	}
	s := strings.TrimSpace(note.Value)
	if utf8.RuneCountInString(s) > maxNoteLength {
		return pgtype.Text{}, errors.New("note must be at most 2000 characters")
	}
	isForbidden := func(r rune) bool {
		return unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t'
	}
	if strings.IndexFunc(s, isForbidden) >= 0 {
		return pgtype.Text{}, errors.New("note must not contain control characters")
	}
	return textOrNull(s), nil
}

// normalizeTagNames trims each name, drops empty ones and duplicates, and
// returns the rest sorted. It rejects names that tags.name cannot store: names
// longer than maxTagNameLength runes, and names containing control characters
// (Postgres rejects NUL in text, which would otherwise surface as a 500).
func normalizeTagNames(names []string) ([]string, error) {
	if len(names) > maxTagsPerBookmark {
		return nil, fmt.Errorf("at most %d tags are allowed", maxTagsPerBookmark)
	}
	seen := make(map[string]struct{}, len(names))
	out := make([]string, 0, len(names))
	for _, name := range names {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		if utf8.RuneCountInString(name) > maxTagNameLength {
			return nil, errors.New("tag name must be at most 100 characters")
		}
		if strings.IndexFunc(name, unicode.IsControl) >= 0 {
			return nil, errors.New("tag name must not contain control characters")
		}
		if _, dup := seen[name]; dup {
			continue
		}
		seen[name] = struct{}{}
		out = append(out, name)
	}
	sort.Strings(out)
	return out, nil
}
