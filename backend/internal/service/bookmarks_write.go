package service

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"sort"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	db "github.com/travail/vellichor/backend/internal/db/sqlc"
	"github.com/travail/vellichor/backend/internal/repository"
)

// Create registers a URL for userID in a single transaction and schedules
// asynchronous page metadata fetching when the page is still pending.
func (s *BookmarkService) Create(ctx context.Context, userID uuid.UUID, req BookmarkInput) (Bookmark, error) {
	normalized, err := normalizeBookmarkURL(req.URL)
	if err != nil {
		return Bookmark{}, invalidInput(err.Error())
	}
	input, err := parseBookmarkInput(req)
	if err != nil {
		return Bookmark{}, invalidInput(err.Error())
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
		for _, name := range input.tagNames {
			if txErr := addBookmarkTag(ctx, q, bookmark.ID, name); txErr != nil {
				return txErr
			}
		}

		tags, txErr = q.GetTagsByBookmarkID(ctx, bookmark.ID)
		return txErr
	})
	if err != nil {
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
			if normErr != nil || normalized.String() != pageURL.String() {
				return ErrURLImmutable
			}
		}

		if txErr := replaceBookmarkTags(ctx, q, row.BookmarkID, input.tagNames); txErr != nil {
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

		tags, txErr = q.GetTagsByBookmarkID(ctx, row.BookmarkID)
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
	return s.repo.WithinTx(ctx, func(q db.Querier) error {
		row, err := q.GetBookmarkWithPageByIDAndUserIDForUpdate(ctx, db.GetBookmarkWithPageByIDAndUserIDForUpdateParams{
			ID:     bookmarkID,
			UserID: userID,
		})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrBookmarkNotFound
			}
			return err
		}
		return q.DeleteBookmarkByIDAndUserID(ctx, db.DeleteBookmarkByIDAndUserIDParams{
			ID:     row.BookmarkID,
			UserID: userID,
		})
	})
}

func addBookmarkTag(ctx context.Context, q db.Querier, bookmarkID uuid.UUID, name string) error {
	tag, err := q.GetOrCreateTag(ctx, db.GetOrCreateTagParams{ID: uuid.New(), Name: name})
	if err != nil {
		return err
	}
	return q.CreateBookmarkTag(ctx, db.CreateBookmarkTagParams{BookmarkID: bookmarkID, TagID: tag.ID})
}

// replaceBookmarkTags updates tags in a single pass over the sorted union of
// removed and added tag names so concurrent swaps cannot deadlock.
func replaceBookmarkTags(ctx context.Context, q db.Querier, bookmarkID uuid.UUID, wantNames []string) error {
	current, err := q.GetTagsByBookmarkID(ctx, bookmarkID)
	if err != nil {
		return err
	}
	have := make(map[string]db.Tag, len(current))
	for _, tag := range current {
		have[tag.Name] = tag
	}
	want := make(map[string]struct{}, len(wantNames))
	for _, name := range wantNames {
		want[name] = struct{}{}
	}

	names := make([]string, 0, len(have)+len(want))
	for name := range have {
		names = append(names, name)
	}
	for name := range want {
		if _, kept := have[name]; !kept {
			names = append(names, name)
		}
	}
	sort.Strings(names)

	for _, name := range names {
		old, linked := have[name]
		_, wanted := want[name]
		switch {
		case linked && !wanted:
			if err := q.DeleteBookmarkTag(ctx, db.DeleteBookmarkTagParams{BookmarkID: bookmarkID, TagID: old.ID}); err != nil {
				return err
			}
		case !linked && wanted:
			if err := addBookmarkTag(ctx, q, bookmarkID, name); err != nil {
				return err
			}
		}
	}
	return nil
}
