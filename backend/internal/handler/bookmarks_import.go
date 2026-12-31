package handler

import (
	"context"
	"errors"
	"io"

	"github.com/travail/vellichor/backend/internal/api"
	"github.com/travail/vellichor/backend/internal/service"
)

const (
	// MaxImportFileBytes caps the uploaded import file size at 10 MiB.
	MaxImportFileBytes     = 10 << 20
	errCodePayloadTooLarge = "payload_too_large"
)

// ImportBookmarks imports bookmarks from a Netscape HTML or vellichor JSON (v1) file.
func (h *Handler) ImportBookmarks(ctx context.Context, req *api.ImportBookmarksReq) (api.ImportBookmarksRes, error) {
	userID, err := requireUserID(ctx)
	if err != nil {
		return nil, err
	}

	data, err := io.ReadAll(io.LimitReader(req.File.File, MaxImportFileBytes+1))
	if err != nil {
		return apiError[api.ImportBookmarksBadRequest](ctx, errCodeInvalidRequest, "failed to read uploaded file"), nil
	}
	if len(data) > MaxImportFileBytes {
		return apiError[api.ImportBookmarksRequestEntityTooLarge](ctx, errCodePayloadTooLarge, "import file must be at most 10 MiB"), nil
	}

	var format service.ImportFormat
	switch req.Format.Or(api.ImportBookmarksReqFormatAuto) {
	case api.ImportBookmarksReqFormatHTML:
		format = service.ImportFormatHTML
	case api.ImportBookmarksReqFormatJSON:
		format = service.ImportFormatJSON
	default:
		format = service.ImportFormatAuto
	}

	var onDup service.DuplicateStrategy
	switch req.OnDuplicate.Or(api.ImportBookmarksReqOnDuplicateSkip) {
	case api.ImportBookmarksReqOnDuplicateMerge:
		onDup = service.DuplicateMerge
	default:
		onDup = service.DuplicateSkip
	}

	res, err := h.bookmarks.Import(ctx, userID, data, service.ImportOptions{
		Filename:    req.File.Name,
		Format:      format,
		OnDuplicate: onDup,
	})
	if err != nil {
		if errors.Is(err, service.ErrInvalidInput) {
			return apiError[api.ImportBookmarksBadRequest](ctx, errCodeInvalidRequest, err.Error()), nil
		}
		return nil, err
	}

	importErrors := make([]api.BookmarkImportError, len(res.Errors))
	for i, e := range res.Errors {
		item := api.BookmarkImportError{
			Index:  e.Index,
			Reason: e.Reason,
		}
		if e.URL != "" {
			item.URL = api.NewOptString(e.URL)
		}
		importErrors[i] = item
	}

	return &api.BookmarkImportResult{
		Total:   res.Total,
		Created: res.Created,
		Merged:  res.Merged,
		Skipped: res.Skipped,
		Failed:  res.Failed,
		Errors:  importErrors,
	}, nil
}
