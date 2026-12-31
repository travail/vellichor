package handler

import (
	"context"
	"errors"

	"github.com/travail/vellichor/backend/internal/api"
	"github.com/travail/vellichor/backend/internal/auth"
	"github.com/travail/vellichor/backend/internal/service"
)

// CreateBookmark registers the URL for the authenticated user.
func (h *Handler) CreateBookmark(ctx context.Context, req *api.BookmarkInput) (api.CreateBookmarkRes, error) {
	userID, ok := auth.UserIDFromContext(ctx)
	if !ok {
		return nil, errors.New("handler: authenticated user ID missing from context")
	}

	item, err := h.bookmarks.Create(ctx, userID, bookmarkInputToService(req))
	if err != nil {
		switch {
		case errors.Is(err, service.ErrInvalidInput):
			return &api.CreateBookmarkBadRequest{Message: err.Error()}, nil
		case errors.Is(err, service.ErrBookmarkAlreadyExists):
			return &api.CreateBookmarkConflict{Message: err.Error()}, nil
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
	userID, ok := auth.UserIDFromContext(ctx)
	if !ok {
		return nil, errors.New("handler: authenticated user ID missing from context")
	}

	item, err := h.bookmarks.Update(ctx, userID, params.ID, bookmarkInputToService(req))
	if err != nil {
		switch {
		case errors.Is(err, service.ErrInvalidInput), errors.Is(err, service.ErrURLImmutable):
			return &api.UpdateBookmarkBadRequest{Message: err.Error()}, nil
		case errors.Is(err, service.ErrBookmarkNotFound):
			return &api.UpdateBookmarkNotFound{Message: err.Error()}, nil
		default:
			return nil, err
		}
	}
	res := bookmarkToAPI(item)
	return &res, nil
}

// RefreshBookmarkMeta schedules an asynchronous metadata refresh for one bookmark.
func (h *Handler) RefreshBookmarkMeta(ctx context.Context, params api.RefreshBookmarkMetaParams) (api.RefreshBookmarkMetaRes, error) {
	userID, ok := auth.UserIDFromContext(ctx)
	if !ok {
		return nil, errors.New("handler: authenticated user ID missing from context")
	}

	item, err := h.bookmarks.RefreshMeta(ctx, userID, params.ID)
	if err != nil {
		if errors.Is(err, service.ErrBookmarkNotFound) {
			return &api.RefreshBookmarkMetaNotFound{Message: err.Error()}, nil
		}
		return nil, err
	}
	res := bookmarkToAPI(item)
	return &res, nil
}

// DeleteBookmark deletes one bookmark of the authenticated user.
func (h *Handler) DeleteBookmark(ctx context.Context, params api.DeleteBookmarkParams) (api.DeleteBookmarkRes, error) {
	userID, ok := auth.UserIDFromContext(ctx)
	if !ok {
		return nil, errors.New("handler: authenticated user ID missing from context")
	}

	if err := h.bookmarks.Delete(ctx, userID, params.ID); err != nil {
		if errors.Is(err, service.ErrBookmarkNotFound) {
			return &api.DeleteBookmarkNotFound{Message: err.Error()}, nil
		}
		return nil, err
	}
	return &api.DeleteBookmarkNoContent{}, nil
}
