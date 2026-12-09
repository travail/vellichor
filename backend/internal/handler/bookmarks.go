package handler

import (
	"context"
	"errors"
	"log"
	"net/url"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/travail/vellichor/backend/internal/api"
	"github.com/travail/vellichor/backend/internal/auth"
	db "github.com/travail/vellichor/backend/internal/db/sqlc"
	"github.com/travail/vellichor/backend/internal/pagemeta"
)

// maxTagNameLength is the length limit of tags.name (VARCHAR(100)), counted
// in runes.
const maxTagNameLength = 100

// bookmarksUserPageKey is the unique constraint on bookmarks(user_id, page_id)
// added by migration 00007. Its violation means the user has already
// bookmarked the page.
const bookmarksUserPageKey = "bookmarks_user_id_page_id_key"

// CreateBookmark registers the URL for the authenticated user. The page and
// tags are fetched by URL / name and created when missing; everything is
// written in one transaction. Registering a URL the user has already
// bookmarked responds 409. The 401 response for an unauthenticated request is
// produced by the security layer before this handler runs.
func (h *Handler) CreateBookmark(ctx context.Context, req *api.BookmarkInput) (api.CreateBookmarkRes, error) {
	userID, ok := auth.UserIDFromContext(ctx)
	if !ok {
		return nil, errors.New("handler: authenticated user ID missing from context")
	}

	if (req.URL.Scheme != "http" && req.URL.Scheme != "https") || req.URL.Host == "" {
		return &api.CreateBookmarkBadRequest{Message: "url must be an absolute http or https URL"}, nil
	}
	// ogen leaves Tags nil when the request omits it (see backend/ogen.yml),
	// which normalizeTagNames treats as an empty list.
	tagNames, err := normalizeTagNames(req.Tags)
	if err != nil {
		return &api.CreateBookmarkBadRequest{Message: err.Error()}, nil
	}

	note, err := normalizeNote(req.Note)
	if err != nil {
		return &api.CreateBookmarkBadRequest{Message: err.Error()}, nil
	}

	var rate pgtype.Int2
	if req.Rate.IsSet() && !req.Rate.IsNull() {
		rate = pgtype.Int2{Int16: int16(req.Rate.Value), Valid: true}
	}

	// The fetch can take seconds, so it runs before the transaction opens and no
	// connection or lock is held meanwhile.
	meta, err := h.fetchPageMeta(ctx, req.URL)
	if err != nil {
		return nil, err
	}

	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	// After a successful Commit, Rollback is a no-op that returns ErrTxClosed.
	defer func() { _ = tx.Rollback(ctx) }()
	q := db.New(h.pool).WithTx(tx)

	page, err := q.GetOrCreatePage(ctx, db.GetOrCreatePageParams{
		ID:  uuid.New(),
		Url: req.URL.String(),
	})
	if err != nil {
		return nil, err
	}

	bookmark, err := q.CreateBookmark(ctx, db.CreateBookmarkParams{
		ID:       uuid.New(),
		UserID:   userID,
		PageID:   page.ID,
		Rate:     rate,
		Note:     note,
		IsPublic: req.IsPublic.Or(false),
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == uniqueViolation && pgErr.ConstraintName == bookmarksUserPageKey {
			return &api.CreateBookmarkConflict{Message: "url already bookmarked"}, nil
		}
		return nil, err
	}

	// Store the fetched metadata only once the bookmark is created, so a 409
	// leaves the page untouched. Only columns that are still empty are filled.
	if meta != (pagemeta.Meta{}) {
		page, err = q.UpdatePageMetaIfEmpty(ctx, db.UpdatePageMetaIfEmptyParams{
			ID:          page.ID,
			Title:       textOrNull(meta.Title),
			Description: textOrNull(meta.Description),
			FaviconUrl:  textOrNull(meta.FaviconURL),
		})
		if err != nil {
			return nil, err
		}
	}

	// tagNames is sorted, so every request takes the tag row locks in the same
	// order and concurrent requests cannot deadlock.
	for _, name := range tagNames {
		tag, err := q.GetOrCreateTag(ctx, db.GetOrCreateTagParams{ID: uuid.New(), Name: name})
		if err != nil {
			return nil, err
		}
		if err := q.CreateBookmarkTag(ctx, db.CreateBookmarkTagParams{BookmarkID: bookmark.ID, TagID: tag.ID}); err != nil {
			return nil, err
		}
		if err := q.IncrementTagBookmarkCount(ctx, tag.ID); err != nil {
			return nil, err
		}
	}

	// Read the tags back so their order matches GetTagsByBookmarkID, which
	// later APIs use.
	tags, err := q.GetTagsByBookmarkID(ctx, bookmark.ID)
	if err != nil {
		return nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}

	items := make([]api.Tag, 0, len(tags))
	for _, tag := range tags {
		items = append(items, api.Tag{
			ID:        tag.ID,
			Name:      tag.Name,
			CreatedAt: tag.CreatedAt.Time,
			UpdatedAt: tag.UpdatedAt.Time,
		})
	}

	res := &api.Bookmark{
		ID:        bookmark.ID,
		Page:      pageToAPI(page, req.URL),
		Tags:      items,
		IsPublic:  bookmark.IsPublic,
		CreatedAt: bookmark.CreatedAt.Time,
		UpdatedAt: bookmark.UpdatedAt.Time,
	}
	if bookmark.Rate.Valid {
		res.Rate = api.NewOptNilInt(int(bookmark.Rate.Int16))
	} else {
		res.Rate.SetToNull()
	}
	res.Note = optNilString(bookmark.Note)
	return res, nil
}

// fetchPageMeta fetches the metadata of pageURL when a fetcher is configured
// and the page has none stored yet: the page is new, or its title,
// description and favicon_url are all NULL. A failed fetch is logged and
// yields empty metadata, because registering the bookmark must not depend on
// the page being reachable. Only a database error is returned.
func (h *Handler) fetchPageMeta(ctx context.Context, pageURL url.URL) (pagemeta.Meta, error) {
	if h.meta == nil {
		return pagemeta.Meta{}, nil
	}
	page, err := h.queries.GetPageByURL(ctx, pageURL.String())
	switch {
	case err == nil:
		if page.Title.Valid || page.Description.Valid || page.FaviconUrl.Valid {
			return pagemeta.Meta{}, nil
		}
	case errors.Is(err, pgx.ErrNoRows):
	default:
		return pagemeta.Meta{}, err
	}

	meta, err := h.meta.Fetch(ctx, &pageURL)
	if err != nil {
		// Log the host only: the query string of the URL may hold a secret.
		log.Printf("handler: fetch page metadata for %s: %v", pageURL.Hostname(), err)
		return pagemeta.Meta{}, nil
	}
	return meta, nil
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

// maxNoteLength is the length limit of bookmarks.note, counted in runes. The
// spec's maxLength and the column's CHECK constraint use the same limit; the
// generated request validation answers 400 before a handler runs.
const maxNoteLength = 2000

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
