package handler

import (
	"bytes"
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/travail/vellichor/backend/internal/api"
	"github.com/travail/vellichor/backend/internal/auth"
	"github.com/travail/vellichor/backend/internal/bookmarkhtml"
)

const exportFileName = "vellichor-bookmarks.html"

// ExportBookmarks returns every bookmark of the authenticated user as a
// Netscape bookmark file. The 401 response for an unauthenticated request is
// produced by the security layer before this handler runs.
//
// The bookmarks and their tags are read with two queries, as ListBookmarks
// does, so they may come from different snapshots. A bookmark created or
// retagged in between is exported with the tags of one moment or the other,
// which is acceptable for a backup. The whole file is built in memory, which
// is fine for the personal collections this app holds.
func (h *Handler) ExportBookmarks(ctx context.Context) (api.ExportBookmarksRes, error) {
	userID, ok := auth.UserIDFromContext(ctx)
	if !ok {
		return nil, errors.New("handler: authenticated user ID missing from context")
	}

	rows, err := h.queries.ListAllBookmarksWithPageByUserID(ctx, userID)
	if err != nil {
		return nil, err
	}

	var tagsByBookmark map[uuid.UUID][]api.Tag
	if len(rows) > 0 {
		ids := make([]uuid.UUID, 0, len(rows))
		for _, r := range rows {
			ids = append(ids, r.BookmarkID)
		}
		tagsByBookmark, err = h.tagsByBookmarkIDs(ctx, ids)
		if err != nil {
			return nil, err
		}
	}

	entries := make([]bookmarkhtml.Entry, 0, len(rows))
	for _, r := range rows {
		tags := make([]string, 0, len(tagsByBookmark[r.BookmarkID]))
		for _, tag := range tagsByBookmark[r.BookmarkID] {
			tags = append(tags, tag.Name)
		}
		entries = append(entries, bookmarkhtml.Entry{
			URL:         r.PageUrl,
			Title:       r.PageTitle.String,
			Description: r.PageDescription.String,
			Tags:        tags,
			AddedAt:     r.BookmarkCreatedAt.Time,
			ModifiedAt:  r.BookmarkUpdatedAt.Time,
		})
	}

	var buf bytes.Buffer
	if err := bookmarkhtml.Write(&buf, entries); err != nil {
		return nil, err
	}
	return &api.ExportBookmarksOKHeaders{
		ContentDisposition: api.NewOptString(`attachment; filename="` + exportFileName + `"`),
		Response:           api.ExportBookmarksOK{Data: &buf},
	}, nil
}
