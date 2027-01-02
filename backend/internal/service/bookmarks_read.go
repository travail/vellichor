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
	tags       []string
	tagMode    string
	untagged   pgtype.Bool
	minRate    pgtype.Int2
	isPublic   pgtype.Bool
	isRead     pgtype.Bool
	isArchived pgtype.Bool
	isPinned   pgtype.Bool
	metaStatus pgtype.Text
	domain     pgtype.Text
	sortBy     string
}

func boolFilter(v *bool) pgtype.Bool {
	if v == nil {
		return pgtype.Bool{}
	}
	return pgtype.Bool{Bool: *v, Valid: true}
}

func newBookmarkFilter(params ListBookmarksParams) (bookmarkFilter, error) {
	f := bookmarkFilter{
		tagMode: "and",
		sortBy:  "created_desc",
	}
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
	if len(params.Tags) > 0 {
		tags, err := normalizeFilterTagNames(params.Tags)
		if err != nil {
			return f, invalidInput(err.Error())
		}
		if len(tags) > 0 {
			f.tags = tags
		}
	}
	if params.TagMode != "" {
		switch params.TagMode {
		case "and", "or":
			f.tagMode = params.TagMode
		default:
			return f, invalidInput("tagMode must be 'and' or 'or'")
		}
	}
	f.untagged = boolFilter(params.Untagged)
	if params.MinRate != nil {
		f.minRate = pgtype.Int2{Int16: int16(*params.MinRate), Valid: true}
	}
	f.isPublic = boolFilter(params.IsPublic)
	f.isRead = boolFilter(params.IsRead)
	f.isArchived = boolFilter(params.IsArchived)
	f.isPinned = boolFilter(params.IsPinned)
	if params.MetaStatus != nil {
		switch *params.MetaStatus {
		case "pending", "fetched", "failed":
			f.metaStatus = pgtype.Text{String: *params.MetaStatus, Valid: true}
		default:
			return f, invalidInput("metaStatus must be 'pending', 'fetched', or 'failed'")
		}
	}
	if params.Domain != nil {
		if !utf8.ValidString(*params.Domain) || strings.IndexFunc(*params.Domain, unicode.IsControl) >= 0 {
			return f, invalidInput("domain must be valid UTF-8 without control characters")
		}
		if domain := strings.ToLower(strings.TrimSpace(*params.Domain)); domain != "" {
			if utf8.RuneCountInString(domain) > maxDomainLength {
				return f, invalidInput("domain must be at most 255 characters")
			}
			f.domain = pgtype.Text{String: domain, Valid: true}
		}
	}
	if params.Sort != "" {
		switch params.Sort {
		case "created_desc", "created_asc", "updated_desc", "updated_asc", "rate_desc", "rate_asc":
			f.sortBy = params.Sort
		default:
			return f, invalidInput("sort must be one of created_desc, created_asc, updated_desc, updated_asc, rate_desc, rate_asc")
		}
	}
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
		Tags:       filter.tags,
		TagMode:    filter.tagMode,
		Untagged:   filter.untagged,
		MinRate:    filter.minRate,
		IsPublic:   filter.isPublic,
		IsRead:     filter.isRead,
		IsArchived: filter.isArchived,
		IsPinned:   filter.isPinned,
		MetaStatus: filter.metaStatus,
		Domain:     filter.domain,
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
		Tags:       filter.tags,
		TagMode:    filter.tagMode,
		Untagged:   filter.untagged,
		MinRate:    filter.minRate,
		IsPublic:   filter.isPublic,
		IsRead:     filter.isRead,
		IsArchived: filter.isArchived,
		IsPinned:   filter.isPinned,
		MetaStatus: filter.metaStatus,
		Domain:     filter.domain,
		SortBy:     filter.sortBy,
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
