package handler

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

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
	if !utf8.ValidString(params.Username) || strings.ContainsRune(params.Username, 0) {
		return &api.ListUserBookmarksBadRequest{Message: "username must be valid UTF-8 without NUL characters"}, nil
	}

	user, err := h.queries.GetUserByName(ctx, params.Username)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return &api.ListUserBookmarksNotFound{Message: "user not found"}, nil
		}
		return nil, err
	}

	limit, offset, ok := resolvePagination(params.Page, params.Limit)

	total, err := h.queries.CountPublicBookmarksByUserID(ctx, user.ID)
	if err != nil {
		return nil, err
	}

	if !ok {
		return &api.BookmarkList{Items: []api.Bookmark{}, Total: int(total)}, nil
	}

	rows, err := h.queries.ListPublicBookmarksWithPageByUserID(ctx, db.ListPublicBookmarksWithPageByUserIDParams{
		UserID:    user.ID,
		RowLimit:  limit,
		RowOffset: offset,
	})
	if err != nil {
		return nil, err
	}

	listRows := make([]db.ListBookmarksWithPageByUserIDRow, len(rows))
	for i, r := range rows {
		// The public row has the same columns as the owner's list row, so it
		// converts directly. If the queries ever diverge, this stops compiling.
		listRows[i] = db.ListBookmarksWithPageByUserIDRow(r)
	}
	res, err := h.buildBookmarkList(ctx, total, listRows)
	if err != nil {
		return nil, err
	}
	// The note is the owner's private memo: it is not shown in the public
	// view, even for a public bookmark. Reset it to unset so that the
	// response omits the key.
	for i := range res.Items {
		res.Items[i].Note = api.OptNilString{}
	}
	return res, nil
}
