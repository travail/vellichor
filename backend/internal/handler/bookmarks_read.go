package handler

import (
	"context"
	"errors"

	"github.com/travail/vellichor/backend/internal/api"
	"github.com/travail/vellichor/backend/internal/service"
)

// ListBookmarks returns one page of the authenticated user's bookmarks.
func (h *Handler) ListBookmarks(ctx context.Context, params api.ListBookmarksParams) (api.ListBookmarksRes, error) {
	userID, err := requireUserID(ctx)
	if err != nil {
		return nil, err
	}

	req := service.ListBookmarksParams{
		Page:  params.Page.Or(1),
		Limit: params.Limit.Or(20),
	}
	if params.Q.IsSet() {
		v := params.Q.Value
		req.Q = &v
	}
	if params.Tag.IsSet() {
		v := params.Tag.Value
		req.Tag = &v
	}
	if len(params.Tags) > 0 {
		req.Tags = params.Tags
	}
	if params.TagMode.IsSet() {
		req.TagMode = string(params.TagMode.Value)
	}
	if params.Untagged.IsSet() {
		v := params.Untagged.Value
		req.Untagged = &v
	}
	if params.Rate.IsSet() {
		v := params.Rate.Value
		req.MinRate = &v
	}
	if params.IsPublic.IsSet() {
		v := params.IsPublic.Value
		req.IsPublic = &v
	}
	if params.IsRead.IsSet() {
		v := params.IsRead.Value
		req.IsRead = &v
	}
	if params.IsArchived.IsSet() {
		v := params.IsArchived.Value
		req.IsArchived = &v
	}
	if params.IsPinned.IsSet() {
		v := params.IsPinned.Value
		req.IsPinned = &v
	}
	if params.MetaStatus.IsSet() {
		v := string(params.MetaStatus.Value)
		req.MetaStatus = &v
	}
	if params.Domain.IsSet() {
		v := params.Domain.Value
		req.Domain = &v
	}
	if params.Sort.IsSet() {
		req.Sort = string(params.Sort.Value)
	}

	list, err := h.bookmarks.List(ctx, userID, req)
	if err != nil {
		if errors.Is(err, service.ErrInvalidInput) {
			return apiError[api.ListBookmarksBadRequest](ctx, errCodeInvalidRequest, err.Error()), nil
		}
		return nil, err
	}
	return bookmarkListToAPI(list), nil
}

// GetBookmark returns one bookmark of the authenticated user.
func (h *Handler) GetBookmark(ctx context.Context, params api.GetBookmarkParams) (api.GetBookmarkRes, error) {
	userID, err := requireUserID(ctx)
	if err != nil {
		return nil, err
	}

	item, err := h.bookmarks.Get(ctx, userID, params.ID)
	if err != nil {
		if errors.Is(err, service.ErrBookmarkNotFound) {
			return apiError[api.GetBookmarkNotFound](ctx, errCodeNotFound, err.Error()), nil
		}
		return nil, err
	}
	res := bookmarkToAPI(item)
	return &res, nil
}
