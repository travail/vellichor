package handler

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"sort"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/travail/vellichor/backend/internal/api"
	"github.com/travail/vellichor/backend/internal/auth"
	db "github.com/travail/vellichor/backend/internal/db/sqlc"
)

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

	wantTags, err := normalizeTagNames(req.Tags)
	if err != nil {
		return &api.UpdateBookmarkBadRequest{Message: err.Error()}, nil
	}

	note, err := normalizeNote(req.Note)
	if err != nil {
		return &api.UpdateBookmarkBadRequest{Message: err.Error()}, nil
	}

	var rate pgtype.Int2
	if req.Rate.IsSet() && !req.Rate.IsNull() {
		rate = pgtype.Int2{Int16: int16(req.Rate.Value), Valid: true}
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

	if err := replaceBookmarkTags(ctx, q, row.BookmarkID, wantTags); err != nil {
		return nil, err
	}

	updatedAt, err := q.UpdateBookmarkRateNoteAndVisibility(ctx, db.UpdateBookmarkRateNoteAndVisibilityParams{
		ID:       row.BookmarkID,
		UserID:   userID,
		Rate:     rate,
		Note:     note,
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

	items := make([]api.Tag, 0, len(tags))
	for _, tag := range tags {
		items = append(items, api.Tag{
			ID:        tag.ID,
			Name:      tag.Name,
			CreatedAt: tag.CreatedAt.Time,
			UpdatedAt: tag.UpdatedAt.Time,
		})
	}
	res, err := bookmarkToAPI(bookmarkRow{
		bookmarkID: row.BookmarkID,
		rate:       rate,
		note:       note,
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
	}, items)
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
			tag, err := q.GetOrCreateTag(ctx, db.GetOrCreateTagParams{ID: uuid.New(), Name: name})
			if err != nil {
				return err
			}
			if err := q.CreateBookmarkTag(ctx, db.CreateBookmarkTagParams{BookmarkID: bookmarkID, TagID: tag.ID}); err != nil {
				return err
			}
			if err := q.IncrementTagBookmarkCount(ctx, tag.ID); err != nil {
				return err
			}
		}
	}
	return nil
}
