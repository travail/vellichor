package service

import (
	"bytes"
	"context"

	"github.com/google/uuid"

	"github.com/travail/vellichor/backend/internal/bookmarkhtml"
)

// Export serializes all bookmarks of userID as a Netscape bookmark HTML document.
func (s *BookmarkService) Export(ctx context.Context, userID uuid.UUID) (*bytes.Buffer, error) {
	rows, err := s.repo.ListAllBookmarksWithPageByUserID(ctx, userID)
	if err != nil {
		return nil, err
	}

	var tagsByBookmark map[uuid.UUID][]Tag
	if len(rows) > 0 {
		ids := make([]uuid.UUID, 0, len(rows))
		for _, r := range rows {
			ids = append(ids, r.BookmarkID)
		}
		tagsByBookmark, err = s.tagsByBookmarkIDs(ctx, ids)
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
	return &buf, nil
}
