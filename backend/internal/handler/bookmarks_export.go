package handler

import (
	"context"

	"github.com/travail/vellichor/backend/internal/api"
)

const exportFileName = "vellichor-bookmarks.html"

// ExportBookmarks returns every bookmark of the authenticated user as a Netscape HTML file.
func (h *Handler) ExportBookmarks(ctx context.Context) (api.ExportBookmarksRes, error) {
	userID, err := requireUserID(ctx)
	if err != nil {
		return nil, err
	}

	rc, err := h.bookmarks.Export(ctx, userID)
	if err != nil {
		return nil, err
	}
	return &api.ExportBookmarksOKHeaders{
		ContentDisposition: api.NewOptString(`attachment; filename="` + exportFileName + `"`),
		Response:           api.ExportBookmarksOK{Data: rc},
	}, nil
}
