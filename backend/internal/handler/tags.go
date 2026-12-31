package handler

import (
	"context"
	"errors"

	"github.com/travail/vellichor/backend/internal/api"
	"github.com/travail/vellichor/backend/internal/service"
)

// ListTags returns the tags used by the authenticated user's bookmarks.
func (h *Handler) ListTags(ctx context.Context, params api.ListTagsParams) (api.ListTagsRes, error) {
	userID, err := requireUserID(ctx)
	if err != nil {
		return nil, err
	}

	tags, err := h.tags.List(ctx, userID, params.Q.Or(""))
	if err != nil {
		if errors.Is(err, service.ErrInvalidInput) {
			return apiError[api.ListTagsBadRequest](ctx, errCodeInvalidRequest, err.Error()), nil
		}
		return nil, err
	}

	items := tagsToAPI(tags)
	return &api.TagList{Items: items, Total: len(items)}, nil
}
