package handler

import (
	"context"
	"errors"
	"math"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/travail/vellichor/backend/internal/api"
	db "github.com/travail/vellichor/backend/internal/db/sqlc"
)

// ListUserBookmarks returns one page of a user's public bookmarks, newest
// first, with their pages and tags. The operation needs no authentication.
//
// Only bookmarks with is_public set are visible: both the items and total
// count public bookmarks alone, so the response reveals nothing about the
// private ones. An unknown username responds 404, as the spec requires; a known
// user without public bookmarks gets an empty list.
func (h *Handler) ListUserBookmarks(ctx context.Context, params api.ListUserBookmarksParams) (api.ListUserBookmarksRes, error) {
	user, err := h.queries.GetUserByName(ctx, params.Username)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return &api.Error{Message: "user not found"}, nil
		}
		return nil, err
	}

	page := int64(params.Page.Or(1))
	limit := int64(params.Limit.Or(20))

	total, err := h.queries.CountPublicBookmarksByUserID(ctx, user.ID)
	if err != nil {
		return nil, err
	}

	res := &api.BookmarkList{Items: []api.Bookmark{}, Total: int(total)}

	// See ListBookmarks: an offset beyond int32 can never match a row.
	if page-1 > math.MaxInt32/limit {
		return res, nil
	}
	offset := (page - 1) * limit

	rows, err := h.queries.ListPublicBookmarksWithPageByUserID(ctx, db.ListPublicBookmarksWithPageByUserIDParams{
		UserID:    user.ID,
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
		// The public row has the same columns as the owner's list row, so it
		// converts directly. If the queries ever diverge, this stops compiling.
		item, err := rowToAPI(db.ListBookmarksWithPageByUserIDRow(r), tagsByBookmark[r.BookmarkID])
		if err != nil {
			return nil, err
		}
		// The note is the owner's private memo: it is not shown in the public
		// view, even for a public bookmark. Reset it to unset so that the
		// response omits the key.
		item.Note = api.OptNilString{}
		res.Items = append(res.Items, item)
	}
	return res, nil
}
