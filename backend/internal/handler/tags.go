package handler

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/travail/vellichor/backend/internal/api"
	"github.com/travail/vellichor/backend/internal/auth"
	db "github.com/travail/vellichor/backend/internal/db/sqlc"
)

// ListTags returns the tags used by the authenticated user's bookmarks,
// ordered by name. When q is given, only tags whose name starts with q are
// returned (a literal, case-sensitive prefix match). The 401 response for an
// unauthenticated request is produced by the security layer before this
// handler runs.
func (h *Handler) ListTags(ctx context.Context, params api.ListTagsParams) (api.ListTagsRes, error) {
	userID, ok := auth.UserIDFromContext(ctx)
	if !ok {
		return nil, errors.New("handler: authenticated user ID missing from context")
	}

	q := params.Q.Or("")
	if !utf8.ValidString(q) || strings.ContainsRune(q, 0) {
		return &api.ListTagsBadRequest{Message: "q must be valid UTF-8 without NUL characters"}, nil
	}

	rows, err := h.queries.ListTagsByUserID(ctx, db.ListTagsByUserIDParams{
		UserID: userID,
		Q:      q,
	})
	if err != nil {
		return nil, err
	}

	items := tagsToAPI(rows)
	return &api.TagList{Items: items, Total: len(items)}, nil
}
