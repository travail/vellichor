package service

import (
	"context"
	"errors"
	"fmt"
	"net/url"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	db "github.com/travail/vellichor/backend/internal/db/sqlc"
	"github.com/travail/vellichor/backend/internal/repository"
)

// Create registers a URL for userID in a single transaction and schedules
// asynchronous page metadata fetching when the page is still pending.
func (s *BookmarkService) Create(ctx context.Context, userID uuid.UUID, req BookmarkInput) (Bookmark, error) {
	legacyNormalized, err := normalizeBookmarkURLLegacy(req.URL)
	if err != nil {
		return Bookmark{}, invalidInput(err.Error())
	}
	normalized, err := normalizeBookmarkURL(req.URL)
	if err != nil {
		return Bookmark{}, invalidInput(err.Error())
	}
	input, err := parseBookmarkInput(req)
	if err != nil {
		return Bookmark{}, invalidInput(err.Error())
	}

	// Check normalized, legacy (#147), and trailing-slash variants so existing
	// unmigrated rows differing only by a trailing slash return 409.
	candidates := bookmarkLookupURLs(legacyNormalized, normalized)
	existingID, lookupErr := s.repo.GetBookmarkIDByUserIDAndURLs(ctx, db.GetBookmarkIDByUserIDAndURLsParams{
		UserID: userID,
		Urls:   candidates,
	})
	switch {
	case lookupErr == nil:
		return Bookmark{}, &BookmarkAlreadyExistsError{ExistingBookmarkID: existingID}
	case errors.Is(lookupErr, pgx.ErrNoRows):
		// No existing duplicate; continue with normalized URL.
	default:
		return Bookmark{}, lookupErr
	}

	var (
		bookmark db.Bookmark
		page     db.Page
		tags     []db.Tag
	)
	err = s.repo.WithinTx(ctx, func(q db.Querier) error {
		var txErr error
		page, txErr = q.GetOrCreatePage(ctx, db.GetOrCreatePageParams{
			ID:  uuid.New(),
			Url: normalized.String(),
		})
		if txErr != nil {
			return txErr
		}

		bookmark, txErr = q.CreateBookmark(ctx, db.CreateBookmarkParams{
			ID:                uuid.New(),
			UserID:            userID,
			PageID:            page.ID,
			Rate:              input.rate,
			Note:              input.note,
			CustomTitle:       input.customTitle,
			CustomDescription: input.customDescription,
			IsPublic:          req.IsPublic,
		})
		if txErr != nil {
			if repository.IsUniqueViolation(txErr, repository.BookmarksUserPageKey) {
				return ErrBookmarkAlreadyExists
			}
			return txErr
		}

		// input.tagNames is sorted so concurrent requests lock tag rows in the same order.
		tags, txErr = upsertAndLinkBookmarkTags(ctx, q, bookmark.ID, input.tagNames)
		return txErr
	})
	if err != nil {
		if errors.Is(err, ErrBookmarkAlreadyExists) && page.ID != uuid.Nil {
			existingID, lookupErr := s.repo.GetBookmarkIDByUserIDAndPageID(ctx, db.GetBookmarkIDByUserIDAndPageIDParams{
				UserID: userID,
				PageID: page.ID,
			})
			if lookupErr == nil && existingID != uuid.Nil {
				return Bookmark{}, &BookmarkAlreadyExistsError{ExistingBookmarkID: existingID}
			}
		}
		return Bookmark{}, err
	}

	if page.MetaStatus == "pending" && s.metaNotifier != nil {
		s.metaNotifier()
	}

	return bookmarkToDomain(bookmarkRow{
		bookmarkID:        bookmark.ID,
		rate:              bookmark.Rate,
		note:              bookmark.Note,
		customTitle:       bookmark.CustomTitle,
		customDescription: bookmark.CustomDescription,
		isPublic:          bookmark.IsPublic,
		readAt:            bookmark.ReadAt,
		archivedAt:        bookmark.ArchivedAt,
		isPinned:          bookmark.IsPinned,
		createdAt:         bookmark.CreatedAt,
		updatedAt:         bookmark.UpdatedAt,
		page:              page,
	}, tagsToDomain(tags))
}

// Update replaces tags, rate, note, customTitle, customDescription and
// visibility of a bookmark owned by userID.
func (s *BookmarkService) Update(ctx context.Context, userID, bookmarkID uuid.UUID, req BookmarkInput) (Bookmark, error) {
	input, err := parseBookmarkInput(req)
	if err != nil {
		return Bookmark{}, invalidInput(err.Error())
	}

	var (
		row       db.GetBookmarkWithPageByIDAndUserIDForUpdateRow
		updatedAt = bookmarkRow{}
		tags      []db.Tag
	)
	err = s.repo.WithinTx(ctx, func(q db.Querier) error {
		var txErr error
		row, txErr = q.GetBookmarkWithPageByIDAndUserIDForUpdate(ctx, db.GetBookmarkWithPageByIDAndUserIDForUpdateParams{
			ID:     bookmarkID,
			UserID: userID,
		})
		if txErr != nil {
			if errors.Is(txErr, pgx.ErrNoRows) {
				return ErrBookmarkNotFound
			}
			return txErr
		}

		// Checked only after the owner-scoped lookup so another user's bookmark is always 404.
		pageURL, txErr := url.Parse(row.PageUrl)
		if txErr != nil {
			return fmt.Errorf("service: stored page URL %q is invalid: %w", row.PageUrl, txErr)
		}
		if req.URL.String() != pageURL.String() {
			normalized, normErr := normalizeBookmarkURL(req.URL)
			legacyNormalized, legacyErr := normalizeBookmarkURLLegacy(req.URL)
			matched := false
			if normErr == nil && legacyErr == nil {
				for _, c := range bookmarkLookupURLs(legacyNormalized, normalized) {
					if c == pageURL.String() {
						matched = true
						break
					}
				}
			}
			if !matched {
				return ErrURLImmutable
			}
		}

		tags, txErr = replaceBookmarkTags(ctx, q, row.BookmarkID, input.tagNames)
		if txErr != nil {
			return txErr
		}

		ts, txErr := q.UpdateBookmarkRateNoteAndVisibility(ctx, db.UpdateBookmarkRateNoteAndVisibilityParams{
			ID:                row.BookmarkID,
			UserID:            userID,
			Rate:              input.rate,
			Note:              input.note,
			CustomTitle:       input.customTitle,
			CustomDescription: input.customDescription,
			IsPublic:          req.IsPublic,
		})
		if txErr != nil {
			return txErr
		}

		updatedAt.updatedAt = ts
		return nil
	})
	if err != nil {
		return Bookmark{}, err
	}

	return bookmarkToDomain(bookmarkRow{
		bookmarkID:        row.BookmarkID,
		rate:              input.rate,
		note:              input.note,
		customTitle:       input.customTitle,
		customDescription: input.customDescription,
		isPublic:          req.IsPublic,
		readAt:            row.ReadAt,
		archivedAt:        row.ArchivedAt,
		isPinned:          row.IsPinned,
		createdAt:         row.BookmarkCreatedAt,
		updatedAt:         updatedAt.updatedAt,
		page: db.Page{
			ID:          row.PageID,
			Url:         row.PageUrl,
			Title:       row.PageTitle,
			Description: row.PageDescription,
			FaviconUrl:  row.PageFaviconUrl,
			MetaStatus:  row.PageMetaStatus,
		},
	}, tagsToDomain(tags))
}

// UpdateStatus partially updates the owner-only reading queue flags of a
// bookmark owned by userID. At least one field must be specified.
func (s *BookmarkService) UpdateStatus(ctx context.Context, userID, bookmarkID uuid.UUID, req BookmarkStatusInput) (Bookmark, error) {
	if req.IsRead == nil && req.IsArchived == nil && req.IsPinned == nil {
		return Bookmark{}, invalidInput("at least one of isRead, isArchived, or isPinned is required")
	}

	r, err := s.repo.UpdateBookmarkStatus(ctx, db.UpdateBookmarkStatusParams{
		ID:         bookmarkID,
		UserID:     userID,
		IsRead:     boolFilter(req.IsRead),
		IsArchived: boolFilter(req.IsArchived),
		IsPinned:   boolFilter(req.IsPinned),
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

// RefreshMeta schedules an asynchronous metadata refresh for the page of a
// bookmark owned by userID. When skipped due to cooldown, initial queue wait,
// or active lease, the worker is not notified and the returned Bookmark
// reflects the actual DB state.
func (s *BookmarkService) RefreshMeta(ctx context.Context, userID, bookmarkID uuid.UUID) (Bookmark, error) {
	item, err := s.Get(ctx, userID, bookmarkID)
	if err != nil {
		return Bookmark{}, err
	}

	updated, err := s.repo.RequestPageMetaRefresh(ctx, db.RequestPageMetaRefreshParams{
		ID:           item.Page.ID,
		LeaseSeconds: float64(s.leaseSeconds),
	})
	switch {
	case err == nil:
		item.Page.MetaStatus = updated.MetaStatus
		if s.metaNotifier != nil {
			s.metaNotifier()
		}
	case errors.Is(err, pgx.ErrNoRows):
		// Skipped due to cooldown, initial queue wait, or active lease; keep actual DB state.
	default:
		return Bookmark{}, err
	}

	return item, nil
}

// Delete removes one bookmark owned by userID.
func (s *BookmarkService) Delete(ctx context.Context, userID, bookmarkID uuid.UUID) error {
	deleted, err := s.repo.DeleteBookmarkByIDAndUserID(ctx, db.DeleteBookmarkByIDAndUserIDParams{
		ID:     bookmarkID,
		UserID: userID,
	})
	if err != nil {
		return err
	}
	if deleted == 0 {
		return ErrBookmarkNotFound
	}
	return nil
}

func upsertAndLinkBookmarkTags(ctx context.Context, q db.Querier, bookmarkID uuid.UUID, names []string) ([]db.Tag, error) {
	if len(names) == 0 {
		return nil, nil
	}
	ids := make([]uuid.UUID, len(names))
	for i := range names {
		ids[i] = uuid.New()
	}
	rows, err := q.GetOrCreateTags(ctx, db.GetOrCreateTagsParams{Ids: ids, Names: names})
	if err != nil {
		return nil, err
	}
	tagIDs := make([]uuid.UUID, len(rows))
	tags := make([]db.Tag, len(rows))
	for i, r := range rows {
		tagIDs[i] = r.ID
		tags[i] = db.Tag(r)
	}
	if err := q.CreateBookmarkTags(ctx, db.CreateBookmarkTagsParams{BookmarkID: bookmarkID, TagIds: tagIDs}); err != nil {
		return nil, err
	}
	return tags, nil
}

// replaceBookmarkTags updates bookmark tags in bulk and returns the resulting
// tags in database collation order. It re-queries GetTagsByBookmarkID only when
// both kept and newly added tags are non-empty so collation ordering matches
// subsequent reads without resorting in Go.
func replaceBookmarkTags(ctx context.Context, q db.Querier, bookmarkID uuid.UUID, wantNames []string) ([]db.Tag, error) {
	current, err := q.GetTagsByBookmarkID(ctx, bookmarkID)
	if err != nil {
		return nil, err
	}
	want := make(map[string]struct{}, len(wantNames))
	for _, name := range wantNames {
		want[name] = struct{}{}
	}

	have := make(map[string]struct{}, len(current))
	var (
		kept      []db.Tag
		removeIDs []uuid.UUID
	)
	for _, tag := range current {
		have[tag.Name] = struct{}{}
		if _, wanted := want[tag.Name]; wanted {
			kept = append(kept, tag)
		} else {
			removeIDs = append(removeIDs, tag.ID)
		}
	}

	// wantNames is already deduplicated and sorted by normalizeTagNames.
	var addNames []string
	for _, name := range wantNames {
		if _, linked := have[name]; !linked {
			addNames = append(addNames, name)
		}
	}

	if len(removeIDs) > 0 {
		if err := q.DeleteBookmarkTags(ctx, db.DeleteBookmarkTagsParams{BookmarkID: bookmarkID, TagIds: removeIDs}); err != nil {
			return nil, err
		}
	}
	if len(addNames) == 0 {
		return kept, nil
	}
	added, err := upsertAndLinkBookmarkTags(ctx, q, bookmarkID, addNames)
	if err != nil {
		return nil, err
	}
	if len(kept) == 0 {
		return added, nil
	}
	return q.GetTagsByBookmarkID(ctx, bookmarkID)
}
