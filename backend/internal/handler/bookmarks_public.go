package handler

import (
	"context"
	"errors"

	"github.com/travail/vellichor/backend/internal/api"
	"github.com/travail/vellichor/backend/internal/service"
)

// ListUserBookmarks returns one page of a user's public bookmarks without notes.
func (h *Handler) ListUserBookmarks(ctx context.Context, params api.ListUserBookmarksParams) (api.ListUserBookmarksRes, error) {
	list, err := h.bookmarks.ListPublic(ctx, service.ListPublicBookmarksParams{
		Username: params.Username,
		Page:     params.Page.Or(1),
		Limit:    params.Limit.Or(20),
	})
	if err != nil {
		switch {
		case errors.Is(err, service.ErrInvalidInput):
			return apiError[api.ListUserBookmarksBadRequest](ctx, errCodeInvalidRequest, err.Error()), nil
		case errors.Is(err, service.ErrUserNotFound):
			return apiError[api.ListUserBookmarksNotFound](ctx, errCodeNotFound, err.Error()), nil
		default:
			return nil, err
		}
	}
	res := bookmarkListToAPI(list)
	// Omit the note key entirely in public responses.
	for i := range res.Items {
		res.Items[i].Note = api.OptNilString{}
	}
	return res, nil
}
