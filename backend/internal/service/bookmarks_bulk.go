package service

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	db "github.com/travail/vellichor/backend/internal/db/sqlc"
)

const maxBulkBookmarkIDs = 100

// BulkUpdateTags applies removeTags then addTags across owned bookmarks in a
// single transaction. Adding and removing the same tag name keeps the tag.
// Returns the number of owned bookmarks actually modified.
func (s *BookmarkService) BulkUpdateTags(ctx context.Context, userID uuid.UUID, bookmarkIDs []uuid.UUID, addTags, removeTags []string) (int64, error) {
	ids := dedupeUUIDs(bookmarkIDs)
	if len(ids) == 0 {
		return 0, invalidInput("at least one bookmark ID is required")
	}
	if len(ids) > maxBulkBookmarkIDs {
		return 0, invalidInput(fmt.Sprintf("at most %d bookmarks are allowed", maxBulkBookmarkIDs))
	}

	normalizedAdd, err := normalizeTagNames(addTags)
	if err != nil {
		return 0, invalidInput(err.Error())
	}
	normalizedRemove, err := normalizeTagNames(removeTags)
	if err != nil {
		return 0, invalidInput(err.Error())
	}
	if len(normalizedAdd) == 0 && len(normalizedRemove) == 0 {
		return 0, invalidInput("at least one tag to add or remove is required")
	}

	removeSet := make(map[string]struct{}, len(normalizedRemove))
	for _, name := range normalizedRemove {
		removeSet[name] = struct{}{}
	}
	addSet := make(map[string]struct{}, len(normalizedAdd))
	for _, name := range normalizedAdd {
		addSet[name] = struct{}{}
	}

	var affected int64
	err = s.repo.WithinTx(ctx, func(q db.Querier) error {
		lockedIDs, txErr := q.LockBookmarkIDsByIDsAndUserID(ctx, db.LockBookmarkIDsByIDsAndUserIDParams{
			UserID: userID,
			Ids:    ids,
		})
		if txErr != nil {
			return txErr
		}
		if len(lockedIDs) == 0 {
			return nil
		}

		currentRows, txErr := q.GetTagsByBookmarkIDs(ctx, lockedIDs)
		if txErr != nil {
			return txErr
		}
		currentByBookmark := make(map[uuid.UUID]map[string]uuid.UUID, len(lockedIDs))
		for _, r := range currentRows {
			m := currentByBookmark[r.BookmarkID]
			if m == nil {
				m = make(map[string]uuid.UUID)
				currentByBookmark[r.BookmarkID] = m
			}
			m[r.Name] = r.ID
		}

		// Validate the post-operation tag count limit before touching any rows.
		// removeTags is applied before addTags, so a tag in both sets remains.
		for _, bID := range lockedIDs {
			existing := currentByBookmark[bID]
			remaining := 0
			keptNames := make(map[string]struct{}, len(existing))
			for name := range existing {
				if _, removing := removeSet[name]; removing {
					continue
				}
				keptNames[name] = struct{}{}
				remaining++
			}
			addedCount := 0
			for name := range addSet {
				if _, kept := keptNames[name]; !kept {
					addedCount++
				}
			}
			if remaining+addedCount > maxTagsPerBookmark {
				return invalidInput(fmt.Sprintf("at most %d tags are allowed per bookmark", maxTagsPerBookmark))
			}
		}

		touched := make(map[uuid.UUID]struct{})

		// Look up removeTags without creating missing tag rows.
		if len(normalizedRemove) > 0 {
			existingRemoveTags, lookupErr := q.GetTagsByNames(ctx, normalizedRemove)
			if lookupErr != nil {
				return lookupErr
			}
			if len(existingRemoveTags) > 0 {
				removeIDs := make([]uuid.UUID, len(existingRemoveTags))
				for i, t := range existingRemoveTags {
					removeIDs[i] = t.ID
				}
				unlinkedIDs, unlinkErr := q.UnlinkTagsFromBookmarks(ctx, db.UnlinkTagsFromBookmarksParams{
					BookmarkIds: lockedIDs,
					TagIds:      removeIDs,
				})
				if unlinkErr != nil {
					return unlinkErr
				}
				for _, bID := range unlinkedIDs {
					touched[bID] = struct{}{}
				}
			}
		}

		if len(normalizedAdd) > 0 {
			addIDs := make([]uuid.UUID, len(normalizedAdd))
			for i := range normalizedAdd {
				addIDs[i] = uuid.New()
			}
			upsertedTags, upsertErr := q.GetOrCreateTags(ctx, db.GetOrCreateTagsParams{
				Ids:   addIDs,
				Names: normalizedAdd,
			})
			if upsertErr != nil {
				return upsertErr
			}
			tagIDs := make([]uuid.UUID, len(upsertedTags))
			for i, t := range upsertedTags {
				tagIDs[i] = t.ID
			}
			linkedIDs, linkErr := q.LinkTagsToBookmarks(ctx, db.LinkTagsToBookmarksParams{
				BookmarkIds: lockedIDs,
				TagIds:      tagIDs,
			})
			if linkErr != nil {
				return linkErr
			}
			for _, bID := range linkedIDs {
				touched[bID] = struct{}{}
			}
		}

		if len(touched) > 0 {
			touchedIDs := make([]uuid.UUID, 0, len(touched))
			for bID := range touched {
				touchedIDs = append(touchedIDs, bID)
			}
			if txErr = q.TouchBookmarksUpdatedAt(ctx, db.TouchBookmarksUpdatedAtParams{
				UserID: userID,
				Ids:    touchedIDs,
			}); txErr != nil {
				return txErr
			}
		}

		affected = int64(len(touched))
		return nil
	})
	if err != nil {
		return 0, err
	}
	return affected, nil
}

// BulkUpdateVisibility updates is_public only for owned bookmarks whose value
// differs, returning the number of rows updated.
func (s *BookmarkService) BulkUpdateVisibility(ctx context.Context, userID uuid.UUID, bookmarkIDs []uuid.UUID, isPublic bool) (int64, error) {
	ids := dedupeUUIDs(bookmarkIDs)
	if len(ids) == 0 {
		return 0, invalidInput("at least one bookmark ID is required")
	}
	if len(ids) > maxBulkBookmarkIDs {
		return 0, invalidInput(fmt.Sprintf("at most %d bookmarks are allowed", maxBulkBookmarkIDs))
	}
	return s.repo.BulkUpdateBookmarkVisibility(ctx, db.BulkUpdateBookmarkVisibilityParams{
		UserID:   userID,
		Ids:      ids,
		IsPublic: isPublic,
	})
}

// BulkDelete removes owned bookmarks matching bookmarkIDs, returning the number
// of rows deleted.
func (s *BookmarkService) BulkDelete(ctx context.Context, userID uuid.UUID, bookmarkIDs []uuid.UUID) (int64, error) {
	ids := dedupeUUIDs(bookmarkIDs)
	if len(ids) == 0 {
		return 0, invalidInput("at least one bookmark ID is required")
	}
	if len(ids) > maxBulkBookmarkIDs {
		return 0, invalidInput(fmt.Sprintf("at most %d bookmarks are allowed", maxBulkBookmarkIDs))
	}
	return s.repo.BulkDeleteBookmarks(ctx, db.BulkDeleteBookmarksParams{
		UserID: userID,
		Ids:    ids,
	})
}
