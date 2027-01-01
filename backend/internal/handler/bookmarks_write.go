package handler

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/travail/vellichor/backend/internal/api"
	"github.com/travail/vellichor/backend/internal/service"
)

// CreateBookmark registers the URL for the authenticated user.
func (h *Handler) CreateBookmark(ctx context.Context, req *api.BookmarkInput) (api.CreateBookmarkRes, error) {
	userID, err := requireUserID(ctx)
	if err != nil {
		return nil, err
	}

	item, err := h.bookmarks.Create(ctx, userID, bookmarkInputToService(req))
	if err != nil {
		switch {
		case errors.Is(err, service.ErrInvalidInput):
			return apiError[api.CreateBookmarkBadRequest](ctx, errCodeInvalidRequest, err.Error()), nil
		case errors.Is(err, service.ErrBookmarkAlreadyExists):
			base := newAPIError(ctx, errCodeConflict, err.Error())
			res := api.BookmarkConflictError{
				Message:   base.Message,
				Code:      base.Code,
				RequestId: base.RequestId,
			}
			var dupErr *service.BookmarkAlreadyExistsError
			if errors.As(err, &dupErr) && dupErr.ExistingBookmarkID != uuid.Nil {
				res.ExistingBookmarkId = api.NewOptUUID(dupErr.ExistingBookmarkID)
			}
			return &res, nil
		default:
			return nil, err
		}
	}
	res := bookmarkToAPI(item)
	return &res, nil
}

// UpdateBookmark replaces the tags, rate, note, customTitle, customDescription
// and visibility of one bookmark.
func (h *Handler) UpdateBookmark(ctx context.Context, req *api.BookmarkInput, params api.UpdateBookmarkParams) (api.UpdateBookmarkRes, error) {
	userID, err := requireUserID(ctx)
	if err != nil {
		return nil, err
	}

	item, err := h.bookmarks.Update(ctx, userID, params.ID, bookmarkInputToService(req))
	if err != nil {
		switch {
		case errors.Is(err, service.ErrInvalidInput), errors.Is(err, service.ErrURLImmutable):
			return apiError[api.UpdateBookmarkBadRequest](ctx, errCodeInvalidRequest, err.Error()), nil
		case errors.Is(err, service.ErrBookmarkNotFound):
			return apiError[api.UpdateBookmarkNotFound](ctx, errCodeNotFound, err.Error()), nil
		default:
			return nil, err
		}
	}
	res := bookmarkToAPI(item)
	return &res, nil
}

// UpdateBookmarkStatus partially updates owner-only reading queue flags of one bookmark.
func (h *Handler) UpdateBookmarkStatus(ctx context.Context, req *api.BookmarkStatusInput, params api.UpdateBookmarkStatusParams) (api.UpdateBookmarkStatusRes, error) {
	userID, err := requireUserID(ctx)
	if err != nil {
		return nil, err
	}

	var in service.BookmarkStatusInput
	if req.IsRead.IsSet() {
		v := req.IsRead.Value
		in.IsRead = &v
	}
	if req.IsArchived.IsSet() {
		v := req.IsArchived.Value
		in.IsArchived = &v
	}
	if req.IsPinned.IsSet() {
		v := req.IsPinned.Value
		in.IsPinned = &v
	}

	item, err := h.bookmarks.UpdateStatus(ctx, userID, params.ID, in)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrInvalidInput):
			return apiError[api.UpdateBookmarkStatusBadRequest](ctx, errCodeInvalidRequest, err.Error()), nil
		case errors.Is(err, service.ErrBookmarkNotFound):
			return apiError[api.UpdateBookmarkStatusNotFound](ctx, errCodeNotFound, err.Error()), nil
		default:
			return nil, err
		}
	}
	res := bookmarkToAPI(item)
	return &res, nil
}

// RefreshBookmarkMeta schedules an asynchronous metadata refresh for one bookmark.
func (h *Handler) RefreshBookmarkMeta(ctx context.Context, params api.RefreshBookmarkMetaParams) (api.RefreshBookmarkMetaRes, error) {
	userID, err := requireUserID(ctx)
	if err != nil {
		return nil, err
	}

	item, err := h.bookmarks.RefreshMeta(ctx, userID, params.ID)
	if err != nil {
		if errors.Is(err, service.ErrBookmarkNotFound) {
			return apiError[api.RefreshBookmarkMetaNotFound](ctx, errCodeNotFound, err.Error()), nil
		}
		return nil, err
	}
	res := bookmarkToAPI(item)
	return &res, nil
}

// DeleteBookmark deletes one bookmark of the authenticated user.
func (h *Handler) DeleteBookmark(ctx context.Context, params api.DeleteBookmarkParams) (api.DeleteBookmarkRes, error) {
	userID, err := requireUserID(ctx)
	if err != nil {
		return nil, err
	}

	if err := h.bookmarks.Delete(ctx, userID, params.ID); err != nil {
		if errors.Is(err, service.ErrBookmarkNotFound) {
			return apiError[api.DeleteBookmarkNotFound](ctx, errCodeNotFound, err.Error()), nil
		}
		return nil, err
	}
	return &api.DeleteBookmarkNoContent{}, nil
}
