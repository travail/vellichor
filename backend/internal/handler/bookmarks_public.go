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
	// Omit private fields (note and personal reading queue status) in public responses.
	for i := range res.Items {
		res.Items[i].Note = api.OptNilString{}
		res.Items[i].ReadAt = api.OptNilDateTime{}
		res.Items[i].ArchivedAt = api.OptNilDateTime{}
		res.Items[i].IsPinned = api.OptBool{}
	}
	return res, nil
}
