package handler

import (
	"context"
	"errors"

	"github.com/travail/vellichor/backend/internal/api"
	"github.com/travail/vellichor/backend/internal/auth"
	db "github.com/travail/vellichor/backend/internal/db/sqlc"
)

// ListTags returns the tags used by the authenticated user's bookmarks,
// ordered by name. When q is given, only tags whose name starts with q are
// returned (a literal, case-sensitive prefix match). The 401 response for an
// unauthenticated request is produced by the security layer before this
// handler runs, so only *api.TagList is returned here.
func (h *Handler) ListTags(ctx context.Context, params api.ListTagsParams) (api.ListTagsRes, error) {
	userID, ok := auth.UserIDFromContext(ctx)
	if !ok {
		return nil, errors.New("handler: authenticated user ID missing from context")
	}

	rows, err := h.queries.ListTagsByUserID(ctx, db.ListTagsByUserIDParams{
		UserID: userID,
		Q:      params.Q.Or(""),
	})
	if err != nil {
		return nil, err
	}

	items := make([]api.Tag, 0, len(rows))
	for _, row := range rows {
		items = append(items, api.Tag{
			ID:        row.ID,
			Name:      row.Name,
			CreatedAt: row.CreatedAt.Time,
			UpdatedAt: row.UpdatedAt.Time,
		})
	}
	return &api.TagList{Items: items, Total: len(items)}, nil
}
