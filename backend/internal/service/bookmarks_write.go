package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"sort"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	db "github.com/travail/vellichor/backend/internal/db/sqlc"
	"github.com/travail/vellichor/backend/internal/httpmw"
	"github.com/travail/vellichor/backend/internal/pagemeta"
	"github.com/travail/vellichor/backend/internal/repository"
)

// Create registers a URL for userID in a single transaction, fetching page
// metadata before the transaction opens.
func (s *BookmarkService) Create(ctx context.Context, userID uuid.UUID, req BookmarkInput) (Bookmark, error) {
	if (req.URL.Scheme != "http" && req.URL.Scheme != "https") || req.URL.Host == "" {
		return Bookmark{}, invalidInput("url must be an absolute http or https URL")
	}
	input, err := parseBookmarkInput(req)
	if err != nil {
		return Bookmark{}, invalidInput(err.Error())
	}

	// The fetch can take seconds, so it runs before the transaction opens.
	meta, err := s.fetchPageMeta(ctx, req.URL)
	if err != nil {
		return Bookmark{}, err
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
			Url: req.URL.String(),
		})
		if txErr != nil {
			return txErr
		}

		bookmark, txErr = q.CreateBookmark(ctx, db.CreateBookmarkParams{
			ID:       uuid.New(),
			UserID:   userID,
			PageID:   page.ID,
			Rate:     input.rate,
			Note:     input.note,
			IsPublic: req.IsPublic,
		})
		if txErr != nil {
			if repository.IsUniqueViolation(txErr, repository.BookmarksUserPageKey) {
				return ErrBookmarkAlreadyExists
			}
			return txErr
		}

		// Store fetched metadata only after the bookmark succeeds so a 409
		// leaves the page untouched.
		if meta != (pagemeta.Meta{}) {
			page, txErr = q.UpdatePageMetaIfEmpty(ctx, db.UpdatePageMetaIfEmptyParams{
				ID:          page.ID,
				Title:       textOrNull(meta.Title),
				Description: textOrNull(meta.Description),
				FaviconUrl:  textOrNull(meta.FaviconURL),
			})
			if txErr != nil {
				return txErr
			}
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

	return bookmarkToDomain(bookmarkRow{
		bookmarkID: bookmark.ID,
		rate:       bookmark.Rate,
		note:       bookmark.Note,
		isPublic:   bookmark.IsPublic,
		createdAt:  bookmark.CreatedAt,
		updatedAt:  bookmark.UpdatedAt,
		page:       page,
	}, tagsToDomain(tags))
}

func (s *BookmarkService) fetchPageMeta(ctx context.Context, pageURL url.URL) (pagemeta.Meta, error) {
	if s.meta == nil {
		return pagemeta.Meta{}, nil
	}
	page, err := s.repo.GetPageByURL(ctx, pageURL.String())
	switch {
	case err == nil:
		if page.Title.Valid || page.Description.Valid || page.FaviconUrl.Valid {
			return pagemeta.Meta{}, nil
		}
	case errors.Is(err, pgx.ErrNoRows):
	default:
		return pagemeta.Meta{}, err
	}

	meta, err := s.meta.Fetch(ctx, &pageURL)
	if err != nil {
		// Log the host only: the query string of the URL may hold a secret.
		slog.WarnContext(ctx, "fetch page metadata failed",
			"request_id", httpmw.RequestIDFromContext(ctx),
			"host", pageURL.Hostname(),
			"error", err,
		)
		return pagemeta.Meta{}, nil
	}
	return meta, nil
}

// Update replaces tags, rate, note and visibility of a bookmark owned by userID.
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
			return ErrURLImmutable
		}

		if txErr := replaceBookmarkTags(ctx, q, row.BookmarkID, input.tagNames); txErr != nil {
			return txErr
		}

		ts, txErr := q.UpdateBookmarkRateNoteAndVisibility(ctx, db.UpdateBookmarkRateNoteAndVisibilityParams{
			ID:       row.BookmarkID,
			UserID:   userID,
			Rate:     input.rate,
			Note:     input.note,
			IsPublic: req.IsPublic,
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
		bookmarkID: row.BookmarkID,
		rate:       input.rate,
		note:       input.note,
		isPublic:   req.IsPublic,
		createdAt:  row.BookmarkCreatedAt,
		updatedAt:  updatedAt.updatedAt,
		page: db.Page{
			ID:          row.PageID,
			Url:         row.PageUrl,
			Title:       row.PageTitle,
			Description: row.PageDescription,
			FaviconUrl:  row.PageFaviconUrl,
		},
	}, tagsToDomain(tags))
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
