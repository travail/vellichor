package handler

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/url"
	"sort"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/travail/vellichor/backend/internal/api"
	"github.com/travail/vellichor/backend/internal/auth"
	db "github.com/travail/vellichor/backend/internal/db/sqlc"
	"github.com/travail/vellichor/backend/internal/pagemeta"
)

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
	input, err := parseBookmarkInput(req)
	if err != nil {
		return &api.CreateBookmarkBadRequest{Message: err.Error()}, nil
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
		Rate:     input.rate,
		Note:     input.note,
		IsPublic: req.IsPublic.Or(false),
	})
	if err != nil {
		if isUniqueViolation(err, bookmarksUserPageKey) {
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

	// input.tagNames is sorted, so every request takes the tag row locks in the
	// same order and concurrent requests cannot deadlock.
	for _, name := range input.tagNames {
		if err := addBookmarkTag(ctx, q, bookmark.ID, name); err != nil {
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

	res, err := bookmarkToAPI(bookmarkRow{
		bookmarkID: bookmark.ID,
		rate:       bookmark.Rate,
		note:       bookmark.Note,
		isPublic:   bookmark.IsPublic,
		createdAt:  bookmark.CreatedAt,
		updatedAt:  bookmark.UpdatedAt,
		page:       page,
	}, tagsToAPI(tags))
	if err != nil {
		return nil, err
	}
	return &res, nil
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

// UpdateBookmark replaces the tags, rate, note and visibility of one bookmark of
// the authenticated user with the request's. It is a full replacement: omitted
// tags clear the tags, an omitted or null rate clears the rate, an omitted or
// null note clears the note, and an omitted isPublic is false. The URL cannot change; it must match the bookmarked
// page's. A bookmark that does not exist and one that belongs to another user
// both respond 404, whatever the request says. The 401 response for an
// unauthenticated request is produced by the security layer before this
// handler runs.
func (h *Handler) UpdateBookmark(ctx context.Context, req *api.BookmarkInput, params api.UpdateBookmarkParams) (api.UpdateBookmarkRes, error) {
	userID, ok := auth.UserIDFromContext(ctx)
	if !ok {
		return nil, errors.New("handler: authenticated user ID missing from context")
	}

	input, err := parseBookmarkInput(req)
	if err != nil {
		return &api.UpdateBookmarkBadRequest{Message: err.Error()}, nil
	}

	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	// After a successful Commit, Rollback is a no-op that returns ErrTxClosed.
	defer func() { _ = tx.Rollback(ctx) }()
	q := db.New(h.pool).WithTx(tx)

	// The row lock serializes concurrent updates and deletes of this bookmark,
	// so the tag diff below is computed against a state nobody else changes.
	row, err := q.GetBookmarkWithPageByIDAndUserIDForUpdate(ctx, db.GetBookmarkWithPageByIDAndUserIDForUpdateParams{
		ID:     params.ID,
		UserID: userID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return &api.UpdateBookmarkNotFound{Message: "bookmark not found"}, nil
		}
		return nil, err
	}

	// Checked only after the owner-scoped lookup, so that a request for another
	// user's bookmark is a 404 whatever its URL. The stored URL is parsed and
	// re-serialized the way bookmarkToAPI does, so that the page.url a client
	// got from GET is accepted back unchanged.
	pageURL, err := url.Parse(row.PageUrl)
	if err != nil {
		return nil, fmt.Errorf("handler: stored page URL %q is invalid: %w", row.PageUrl, err)
	}
	if req.URL.String() != pageURL.String() {
		return &api.UpdateBookmarkBadRequest{Message: "url cannot be changed"}, nil
	}

	if err := replaceBookmarkTags(ctx, q, row.BookmarkID, input.tagNames); err != nil {
		return nil, err
	}

	updatedAt, err := q.UpdateBookmarkRateNoteAndVisibility(ctx, db.UpdateBookmarkRateNoteAndVisibilityParams{
		ID:       row.BookmarkID,
		UserID:   userID,
		Rate:     input.rate,
		Note:     input.note,
		IsPublic: req.IsPublic.Or(false),
	})
	if err != nil {
		return nil, err
	}

	// Read the tags back so their order matches GetTagsByBookmarkID.
	tags, err := q.GetTagsByBookmarkID(ctx, row.BookmarkID)
	if err != nil {
		return nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}

	res, err := bookmarkToAPI(bookmarkRow{
		bookmarkID: row.BookmarkID,
		rate:       input.rate,
		note:       input.note,
		isPublic:   req.IsPublic.Or(false),
		createdAt:  row.BookmarkCreatedAt,
		updatedAt:  updatedAt,
		page: db.Page{
			ID:          row.PageID,
			Url:         row.PageUrl,
			Title:       row.PageTitle,
			Description: row.PageDescription,
			FaviconUrl:  row.PageFaviconUrl,
		},
	}, tagsToAPI(tags))
	if err != nil {
		return nil, err
	}
	return &res, nil
}

// DeleteBookmark deletes one bookmark of the authenticated user. Its page is
// kept, because other bookmarks may reference it. A bookmark that does not
// exist and one that belongs to another user both respond 404.
func (h *Handler) DeleteBookmark(ctx context.Context, params api.DeleteBookmarkParams) (api.DeleteBookmarkRes, error) {
	userID, ok := auth.UserIDFromContext(ctx)
	if !ok {
		return nil, errors.New("handler: authenticated user ID missing from context")
	}

	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := db.New(h.pool).WithTx(tx)

	row, err := q.GetBookmarkWithPageByIDAndUserIDForUpdate(ctx, db.GetBookmarkWithPageByIDAndUserIDForUpdateParams{
		ID:     params.ID,
		UserID: userID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return &api.DeleteBookmarkNotFound{Message: "bookmark not found"}, nil
		}
		return nil, err
	}

	// Deleting the bookmark cascades to bookmark_tags but not to
	// tags.bookmark_count, so the counts are decremented here. The tags come
	// ordered by name, the order every other request locks tag rows in.
	tags, err := q.GetTagsByBookmarkID(ctx, row.BookmarkID)
	if err != nil {
		return nil, err
	}
	for _, tag := range tags {
		if err := q.DecrementTagBookmarkCount(ctx, tag.ID); err != nil {
			return nil, err
		}
	}

	if err := q.DeleteBookmarkByIDAndUserID(ctx, db.DeleteBookmarkByIDAndUserIDParams{
		ID:     row.BookmarkID,
		UserID: userID,
	}); err != nil {
		return nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &api.DeleteBookmarkNoContent{}, nil
}

// replaceBookmarkTags makes the tags of the bookmark equal to wantNames, which
// normalizeTagNames has already trimmed, deduplicated and sorted. Only the
// difference is written: tags that stay are not touched, removed tags lose
// their link and one from bookmark_count, and added tags are created when
// missing, linked and counted.
//
// Removed and added tags are handled in one pass over the union of both, in
// tag name order. Handling all removals before all additions would let two
// requests that swap tags in opposite directions lock the same tag rows in
// opposite orders and deadlock.
func replaceBookmarkTags(ctx context.Context, q *db.Queries, bookmarkID uuid.UUID, wantNames []string) error {
	current, err := q.GetTagsByBookmarkID(ctx, bookmarkID)
	if err != nil {
		return err
	}
	have := make(map[string]db.Tag, len(current))
	for _, tag := range current {
		have[tag.Name] = tag
	}
	want := make(map[string]struct{}, len(wantNames))
	for _, name := range wantNames {
		want[name] = struct{}{}
	}

	names := make([]string, 0, len(have)+len(want))
	for name := range have {
		names = append(names, name)
	}
	for name := range want {
		if _, kept := have[name]; !kept {
			names = append(names, name)
		}
	}
	sort.Strings(names)

	for _, name := range names {
		old, linked := have[name]
		_, wanted := want[name]
		switch {
		case linked && !wanted:
			if err := q.DeleteBookmarkTag(ctx, db.DeleteBookmarkTagParams{BookmarkID: bookmarkID, TagID: old.ID}); err != nil {
				return err
			}
			if err := q.DecrementTagBookmarkCount(ctx, old.ID); err != nil {
				return err
			}
		case !linked && wanted:
			if err := addBookmarkTag(ctx, q, bookmarkID, name); err != nil {
				return err
			}
		}
	}
	return nil
}
