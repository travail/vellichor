package service

import (
	"context"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	db "github.com/travail/vellichor/backend/internal/db/sqlc"
)

type bookmarkFilter struct {
	q          pgtype.Text
	tag        pgtype.Text
	minRate    pgtype.Int2
	isRead     pgtype.Bool
	isArchived pgtype.Bool
	isPinned   pgtype.Bool
}

func boolFilter(v *bool) pgtype.Bool {
	if v == nil {
		return pgtype.Bool{}
	}
	return pgtype.Bool{Bool: *v, Valid: true}
}

func newBookmarkFilter(params ListBookmarksParams) (bookmarkFilter, error) {
	var f bookmarkFilter
	if params.Q != nil {
		if q := strings.TrimSpace(*params.Q); q != "" {
			if !utf8.ValidString(q) || strings.ContainsRune(q, 0) {
				return f, invalidInput("q must be valid UTF-8 without NUL characters")
			}
			f.q = pgtype.Text{String: likeEscaper.Replace(q), Valid: true}
		}
	}
	if params.Tag != nil {
		if tag := strings.TrimSpace(*params.Tag); tag != "" {
			if !utf8.ValidString(tag) || strings.IndexFunc(tag, unicode.IsControl) >= 0 {
				return f, invalidInput("tag must be valid UTF-8 without control characters")
			}
			f.tag = pgtype.Text{String: tag, Valid: true}
		}
	}
	if params.MinRate != nil {
		f.minRate = pgtype.Int2{Int16: int16(*params.MinRate), Valid: true}
	}
	f.isRead = boolFilter(params.IsRead)
	f.isArchived = boolFilter(params.IsArchived)
	f.isPinned = boolFilter(params.IsPinned)
	return f, nil
}

// List returns one page of the authenticated user's bookmarks.
func (s *BookmarkService) List(ctx context.Context, userID uuid.UUID, params ListBookmarksParams) (BookmarkList, error) {
	limit, offset, ok := resolvePagination(params.Page, params.Limit)

	filter, err := newBookmarkFilter(params)
	if err != nil {
		return BookmarkList{}, err
	}

	total, err := s.repo.CountBookmarksByUserID(ctx, db.CountBookmarksByUserIDParams{
		UserID:     userID,
		Q:          filter.q,
		Tag:        filter.tag,
		MinRate:    filter.minRate,
		IsRead:     filter.isRead,
		IsArchived: filter.isArchived,
		IsPinned:   filter.isPinned,
	})
	if err != nil {
		return BookmarkList{}, err
	}

	if !ok {
		return BookmarkList{Items: []Bookmark{}, Total: int(total)}, nil
	}

	rows, err := s.repo.ListBookmarksWithPageByUserID(ctx, db.ListBookmarksWithPageByUserIDParams{
		UserID:     userID,
		Q:          filter.q,
		Tag:        filter.tag,
		MinRate:    filter.minRate,
		IsRead:     filter.isRead,
		IsArchived: filter.isArchived,
		IsPinned:   filter.isPinned,
		RowLimit:   limit,
		RowOffset:  offset,
	})
	if err != nil {
		return BookmarkList{}, err
	}
	return s.buildBookmarkList(ctx, total, rows)
}

// Get returns one bookmark owned by userID.
func (s *BookmarkService) Get(ctx context.Context, userID, bookmarkID uuid.UUID) (Bookmark, error) {
	r, err := s.repo.GetBookmarkWithPageByIDAndUserID(ctx, db.GetBookmarkWithPageByIDAndUserIDParams{
		ID:     bookmarkID,
		UserID: userID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Bookmark{}, ErrBookmarkNotFound
		}
		return Bookmark{}, err
	}

	tagsByBookmark, err := s.tagsByBookmarkIDs(ctx, []uuid.UUID{r.BookmarkID})
	if err != nil {
		return Bookmark{}, err
	}
	return rowToDomain(db.ListBookmarksWithPageByUserIDRow(r), tagsByBookmark[r.BookmarkID])
}

// ListPublic returns one page of a user's public bookmarks without notes.
func (s *BookmarkService) ListPublic(ctx context.Context, params ListPublicBookmarksParams) (BookmarkList, error) {
	if !utf8.ValidString(params.Username) || strings.ContainsRune(params.Username, 0) {
		return BookmarkList{}, invalidInput("username must be valid UTF-8 without NUL characters")
	}

	user, err := s.repo.GetUserByName(ctx, params.Username)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return BookmarkList{}, ErrUserNotFound
		}
		return BookmarkList{}, err
	}

	limit, offset, ok := resolvePagination(params.Page, params.Limit)

	total, err := s.repo.CountPublicBookmarksByUserID(ctx, user.ID)
	if err != nil {
		return BookmarkList{}, err
	}

	if !ok {
		return BookmarkList{Items: []Bookmark{}, Total: int(total)}, nil
	}

	rows, err := s.repo.ListPublicBookmarksWithPageByUserID(ctx, db.ListPublicBookmarksWithPageByUserIDParams{
		UserID:    user.ID,
		RowLimit:  limit,
		RowOffset: offset,
	})
	if err != nil {
		return BookmarkList{}, err
	}

	listRows := make([]db.ListBookmarksWithPageByUserIDRow, len(rows))
	for i, r := range rows {
		listRows[i] = db.ListBookmarksWithPageByUserIDRow(r)
	}
	res, err := s.buildBookmarkList(ctx, total, listRows)
	if err != nil {
		return BookmarkList{}, err
	}
	// The note and personal reading queue status are never exposed in public views.
	for i := range res.Items {
		res.Items[i].Note = nil
		res.Items[i].ReadAt = nil
		res.Items[i].ArchivedAt = nil
		res.Items[i].IsPinned = false
	}
	return res, nil
}
