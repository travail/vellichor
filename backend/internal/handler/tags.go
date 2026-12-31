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

// ListManagedTags returns the authenticated user's tags with usage counts.
func (h *Handler) ListManagedTags(ctx context.Context, params api.ListManagedTagsParams) (api.ListManagedTagsRes, error) {
	userID, err := requireUserID(ctx)
	if err != nil {
		return nil, err
	}

	sortBy := service.TagSortName
	if params.Sort.IsSet() {
		sortBy = service.TagSort(params.Sort.Value)
	}

	tags, err := h.tags.ListManaged(ctx, userID, params.Q.Or(""), sortBy)
	if err != nil {
		if errors.Is(err, service.ErrInvalidInput) {
			return apiError[api.ListManagedTagsBadRequest](ctx, errCodeInvalidRequest, err.Error()), nil
		}
		return nil, err
	}

	items := make([]api.ManagedTag, 0, len(tags))
	for _, t := range tags {
		items = append(items, managedTagToAPI(t))
	}
	return &api.ManagedTagList{Items: items, Total: len(items)}, nil
}

// RenameTag renames a tag across the authenticated user's bookmarks.
func (h *Handler) RenameTag(ctx context.Context, req *api.RenameTagInput, params api.RenameTagParams) (api.RenameTagRes, error) {
	userID, err := requireUserID(ctx)
	if err != nil {
		return nil, err
	}

	tag, err := h.tags.Rename(ctx, userID, params.ID, req.Name)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrInvalidInput):
			return apiError[api.RenameTagBadRequest](ctx, errCodeInvalidRequest, err.Error()), nil
		case errors.Is(err, service.ErrTagNotFound):
			return apiError[api.RenameTagNotFound](ctx, errCodeNotFound, "tag not found"), nil
		case errors.Is(err, service.ErrConflict):
			return apiError[api.RenameTagConflict](ctx, errCodeConflict, err.Error()), nil
		default:
			return nil, err
		}
	}

	res := managedTagToAPI(tag)
	return &res, nil
}

// MergeTags merges source tags into targetName across the authenticated user's bookmarks.
func (h *Handler) MergeTags(ctx context.Context, req *api.MergeTagsInput) (api.MergeTagsRes, error) {
	userID, err := requireUserID(ctx)
	if err != nil {
		return nil, err
	}

	tag, err := h.tags.Merge(ctx, userID, req.SourceTagIds, req.TargetName)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrInvalidInput):
			return apiError[api.MergeTagsBadRequest](ctx, errCodeInvalidRequest, err.Error()), nil
		case errors.Is(err, service.ErrTagNotFound):
			return apiError[api.MergeTagsNotFound](ctx, errCodeNotFound, "tag not found"), nil
		default:
			return nil, err
		}
	}

	res := managedTagToAPI(tag)
	return &res, nil
}

// DeleteTag removes a tag from all of the authenticated user's bookmarks.
func (h *Handler) DeleteTag(ctx context.Context, params api.DeleteTagParams) (api.DeleteTagRes, error) {
	userID, err := requireUserID(ctx)
	if err != nil {
		return nil, err
	}

	err = h.tags.Delete(ctx, userID, params.ID)
	if err != nil {
		if errors.Is(err, service.ErrTagNotFound) {
			return apiError[api.DeleteTagNotFound](ctx, errCodeNotFound, "tag not found"), nil
		}
		return nil, err
	}

	return &api.DeleteTagNoContent{}, nil
}

func managedTagToAPI(t service.ManagedTag) api.ManagedTag {
	return api.ManagedTag{
		ID:            t.ID,
		Name:          t.Name,
		BookmarkCount: int(t.BookmarkCount),
		CreatedAt:     t.CreatedAt,
		UpdatedAt:     t.UpdatedAt,
	}
}
