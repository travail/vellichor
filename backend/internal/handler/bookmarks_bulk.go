package handler

import (
	"context"
	"errors"

	"github.com/travail/vellichor/backend/internal/api"
	"github.com/travail/vellichor/backend/internal/service"
)

// BulkUpdateBookmarkTags adds and/or removes tags across multiple owned bookmarks.
func (h *Handler) BulkUpdateBookmarkTags(ctx context.Context, req *api.BulkBookmarkTagsInput) (api.BulkUpdateBookmarkTagsRes, error) {
	userID, err := requireUserID(ctx)
	if err != nil {
		return nil, err
	}

	affected, err := h.bookmarks.BulkUpdateTags(ctx, userID, req.BookmarkIds, req.AddTags, req.RemoveTags)
	if err != nil {
		if errors.Is(err, service.ErrInvalidInput) {
			return apiError[api.BulkUpdateBookmarkTagsBadRequest](ctx, errCodeInvalidRequest, err.Error()), nil
		}
		return nil, err
	}

	return &api.BulkOperationResult{Affected: int(affected)}, nil
}

// BulkUpdateBookmarkVisibility updates visibility across multiple owned bookmarks.
func (h *Handler) BulkUpdateBookmarkVisibility(ctx context.Context, req *api.BulkBookmarkVisibilityInput) (api.BulkUpdateBookmarkVisibilityRes, error) {
	userID, err := requireUserID(ctx)
	if err != nil {
		return nil, err
	}

	affected, err := h.bookmarks.BulkUpdateVisibility(ctx, userID, req.BookmarkIds, req.IsPublic)
	if err != nil {
		if errors.Is(err, service.ErrInvalidInput) {
			return apiError[api.BulkUpdateBookmarkVisibilityBadRequest](ctx, errCodeInvalidRequest, err.Error()), nil
		}
		return nil, err
	}

	return &api.BulkOperationResult{Affected: int(affected)}, nil
}

// BulkDeleteBookmarks deletes multiple owned bookmarks.
func (h *Handler) BulkDeleteBookmarks(ctx context.Context, req *api.BulkBookmarkDeleteInput) (api.BulkDeleteBookmarksRes, error) {
	userID, err := requireUserID(ctx)
	if err != nil {
		return nil, err
	}

	affected, err := h.bookmarks.BulkDelete(ctx, userID, req.BookmarkIds)
	if err != nil {
		if errors.Is(err, service.ErrInvalidInput) {
			return apiError[api.BulkDeleteBookmarksBadRequest](ctx, errCodeInvalidRequest, err.Error()), nil
		}
		return nil, err
	}

	return &api.BulkOperationResult{Affected: int(affected)}, nil
}
