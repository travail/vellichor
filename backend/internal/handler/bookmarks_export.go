package handler

import (
	"context"
	"errors"

	"github.com/travail/vellichor/backend/internal/api"
	"github.com/travail/vellichor/backend/internal/auth"
)

const exportFileName = "vellichor-bookmarks.html"

// ExportBookmarks returns every bookmark of the authenticated user as a Netscape HTML file.
func (h *Handler) ExportBookmarks(ctx context.Context) (api.ExportBookmarksRes, error) {
	userID, ok := auth.UserIDFromContext(ctx)
	if !ok {
		return nil, errors.New("handler: authenticated user ID missing from context")
	}

	buf, err := h.bookmarks.Export(ctx, userID)
	if err != nil {
		return nil, err
	}
	return &api.ExportBookmarksOKHeaders{
		ContentDisposition: api.NewOptString(`attachment; filename="` + exportFileName + `"`),
		Response:           api.ExportBookmarksOK{Data: buf},
	}, nil
}
