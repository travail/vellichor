package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	db "github.com/travail/vellichor/backend/internal/db/sqlc"
	"github.com/travail/vellichor/backend/internal/repository"
)

const maxMergeSourceTags = 50

// TagService implements tag listing and owner-scoped tag management operations.
type TagService struct {
	repo repository.TagRepository
}

// NewTagService creates a TagService.
func NewTagService(repo repository.TagRepository) *TagService {
	return &TagService{repo: repo}
}

// List returns the tags used by userID's bookmarks matching the optional prefix q.
func (s *TagService) List(ctx context.Context, userID uuid.UUID, q string) ([]Tag, error) {
	if !utf8.ValidString(q) || strings.ContainsRune(q, 0) {
		return nil, invalidInput("q must be valid UTF-8 without NUL characters")
	}

	rows, err := s.repo.ListTagsByUserID(ctx, db.ListTagsByUserIDParams{
		UserID: userID,
		Q:      q,
	})
	if err != nil {
		return nil, err
	}
	return tagsToDomain(rows), nil
}

// ListManaged returns the tags used by userID's bookmarks together with their
// owner-scoped bookmark counts.
func (s *TagService) ListManaged(ctx context.Context, userID uuid.UUID, q string, sortBy TagSort) ([]ManagedTag, error) {
	if !utf8.ValidString(q) || strings.IndexFunc(q, unicode.IsControl) >= 0 {
		return nil, invalidInput("q must be valid UTF-8 without control characters")
	}
	trimmed := strings.TrimSpace(q)
	if utf8.RuneCountInString(trimmed) > maxTagNameLength {
		return nil, invalidInput(fmt.Sprintf("q must be at most %d characters", maxTagNameLength))
	}

	pattern := ""
	if trimmed != "" {
		pattern = "%" + likeEscaper.Replace(trimmed) + "%"
	}

	if sortBy == TagSortCount {
		rows, err := s.repo.ListManagedTagsByUserIDByCount(ctx, db.ListManagedTagsByUserIDByCountParams{
			UserID:  userID,
			Pattern: pattern,
		})
		if err != nil {
			return nil, err
		}
		out := make([]ManagedTag, 0, len(rows))
		for _, r := range rows {
			out = append(out, ManagedTag{
				ID:            r.ID,
				Name:          r.Name,
				BookmarkCount: r.BookmarkCount,
				CreatedAt:     r.CreatedAt.Time,
				UpdatedAt:     r.UpdatedAt.Time,
			})
		}
		return out, nil
	}

	rows, err := s.repo.ListManagedTagsByUserIDByName(ctx, db.ListManagedTagsByUserIDByNameParams{
		UserID:  userID,
		Pattern: pattern,
	})
	if err != nil {
		return nil, err
	}
	out := make([]ManagedTag, 0, len(rows))
	for _, r := range rows {
		out = append(out, ManagedTag{
			ID:            r.ID,
			Name:          r.Name,
			BookmarkCount: r.BookmarkCount,
			CreatedAt:     r.CreatedAt.Time,
			UpdatedAt:     r.UpdatedAt.Time,
		})
	}
	return out, nil
}

// Rename re-links userID's bookmarks from tagID to a tag named newName. Because
// tags rows are shared globally across users, tags.name is never mutated.
func (s *TagService) Rename(ctx context.Context, userID, tagID uuid.UUID, newName string) (ManagedTag, error) {
	targetName, err := normalizeSingleTagName(newName)
	if err != nil {
		return ManagedTag{}, invalidInput(err.Error())
	}

	var result ManagedTag
	err = s.repo.WithinTx(ctx, func(q db.Querier) error {
		lockedIDs, txErr := q.LockBookmarkIDsByTagIDsAndUserID(ctx, db.LockBookmarkIDsByTagIDsAndUserIDParams{
			UserID: userID,
			TagIds: []uuid.UUID{tagID},
		})
		if txErr != nil {
			return txErr
		}
		if len(lockedIDs) == 0 {
			return ErrTagNotFound
		}

		current, txErr := q.GetManagedTagByIDAndUserID(ctx, db.GetManagedTagByIDAndUserIDParams{
			TagID:  tagID,
			UserID: userID,
		})
		if txErr != nil {
			if errors.Is(txErr, pgx.ErrNoRows) {
				return ErrTagNotFound
			}
			return txErr
		}

		if current.Name == targetName {
			result = managedTagFromRow(current)
			return nil
		}

		if _, txErr = q.GetTagByNameAndUserID(ctx, db.GetTagByNameAndUserIDParams{
			Name:   targetName,
			UserID: userID,
		}); txErr == nil {
			return conflict("tag name is already in use; use merge instead")
		} else if !errors.Is(txErr, pgx.ErrNoRows) {
			return txErr
		}

		targetTag, txErr := q.GetOrCreateTag(ctx, db.GetOrCreateTagParams{
			ID:   uuid.New(),
			Name: targetName,
		})
		if txErr != nil {
			return txErr
		}

		if _, txErr = q.LinkTagToBookmarks(ctx, db.LinkTagToBookmarksParams{
			BookmarkIds: lockedIDs,
			TagID:       targetTag.ID,
		}); txErr != nil {
			return txErr
		}
		if _, txErr = q.UnlinkTagsFromBookmarks(ctx, db.UnlinkTagsFromBookmarksParams{
			BookmarkIds: lockedIDs,
			TagIds:      []uuid.UUID{tagID},
		}); txErr != nil {
			return txErr
		}
		if txErr = q.TouchBookmarksUpdatedAt(ctx, db.TouchBookmarksUpdatedAtParams{
			UserID: userID,
			Ids:    lockedIDs,
		}); txErr != nil {
			return txErr
		}

		updated, txErr := q.GetManagedTagByIDAndUserID(ctx, db.GetManagedTagByIDAndUserIDParams{
			TagID:  targetTag.ID,
			UserID: userID,
		})
		if txErr != nil {
			return txErr
		}
		result = managedTagFromRow(updated)
		return nil
	})
	if err != nil {
		return ManagedTag{}, err
	}
	return result, nil
}

// Merge consolidates sourceTagIDs on userID's bookmarks into a tag named
// targetName. Unused source IDs fail with ErrTagNotFound.
func (s *TagService) Merge(ctx context.Context, userID uuid.UUID, sourceTagIDs []uuid.UUID, targetName string) (ManagedTag, error) {
	sourceIDs := dedupeUUIDs(sourceTagIDs)
	if len(sourceIDs) == 0 {
		return ManagedTag{}, invalidInput("at least one source tag ID is required")
	}
	if len(sourceIDs) > maxMergeSourceTags {
		return ManagedTag{}, invalidInput(fmt.Sprintf("at most %d source tags are allowed", maxMergeSourceTags))
	}

	normalizedTarget, err := normalizeSingleTagName(targetName)
	if err != nil {
		return ManagedTag{}, invalidInput(err.Error())
	}

	var result ManagedTag
	err = s.repo.WithinTx(ctx, func(q db.Querier) error {
		lockedIDs, txErr := q.LockBookmarkIDsByTagIDsAndUserID(ctx, db.LockBookmarkIDsByTagIDsAndUserIDParams{
			UserID: userID,
			TagIds: sourceIDs,
		})
		if txErr != nil {
			return txErr
		}
		if len(lockedIDs) == 0 {
			return ErrTagNotFound
		}

		foundTags, txErr := q.GetTagsByIDsAndUserID(ctx, db.GetTagsByIDsAndUserIDParams{
			TagIds: sourceIDs,
			UserID: userID,
		})
		if txErr != nil {
			return txErr
		}
		if len(foundTags) != len(sourceIDs) {
			return ErrTagNotFound
		}

		if len(sourceIDs) == 1 && foundTags[0].Name == normalizedTarget {
			current, getErr := q.GetManagedTagByIDAndUserID(ctx, db.GetManagedTagByIDAndUserIDParams{
				TagID:  foundTags[0].ID,
				UserID: userID,
			})
			if getErr != nil {
				return getErr
			}
			result = managedTagFromRow(current)
			return nil
		}

		targetTag, txErr := q.GetOrCreateTag(ctx, db.GetOrCreateTagParams{
			ID:   uuid.New(),
			Name: normalizedTarget,
		})
		if txErr != nil {
			return txErr
		}

		touched := make(map[uuid.UUID]struct{})
		linkedIDs, txErr := q.LinkTagToBookmarks(ctx, db.LinkTagToBookmarksParams{
			BookmarkIds: lockedIDs,
			TagID:       targetTag.ID,
		})
		if txErr != nil {
			return txErr
		}
		for _, id := range linkedIDs {
			touched[id] = struct{}{}
		}

		removeIDs := make([]uuid.UUID, 0, len(sourceIDs))
		for _, id := range sourceIDs {
			if id != targetTag.ID {
				removeIDs = append(removeIDs, id)
			}
		}
		if len(removeIDs) > 0 {
			unlinkedIDs, unlinkErr := q.UnlinkTagsFromBookmarks(ctx, db.UnlinkTagsFromBookmarksParams{
				BookmarkIds: lockedIDs,
				TagIds:      removeIDs,
			})
			if unlinkErr != nil {
				return unlinkErr
			}
			for _, id := range unlinkedIDs {
				touched[id] = struct{}{}
			}
		}

		if len(touched) > 0 {
			touchedIDs := make([]uuid.UUID, 0, len(touched))
			for id := range touched {
				touchedIDs = append(touchedIDs, id)
			}
			if txErr = q.TouchBookmarksUpdatedAt(ctx, db.TouchBookmarksUpdatedAtParams{
				UserID: userID,
				Ids:    touchedIDs,
			}); txErr != nil {
				return txErr
			}
		}

		updated, txErr := q.GetManagedTagByIDAndUserID(ctx, db.GetManagedTagByIDAndUserIDParams{
			TagID:  targetTag.ID,
			UserID: userID,
		})
		if txErr != nil {
			return txErr
		}
		result = managedTagFromRow(updated)
		return nil
	})
	if err != nil {
		return ManagedTag{}, err
	}
	return result, nil
}

// Delete detaches tagID from all of userID's bookmarks. Orphan tags rows are
// left for DeleteOrphanTags to reclaim.
func (s *TagService) Delete(ctx context.Context, userID, tagID uuid.UUID) error {
	return s.repo.WithinTx(ctx, func(q db.Querier) error {
		lockedIDs, txErr := q.LockBookmarkIDsByTagIDsAndUserID(ctx, db.LockBookmarkIDsByTagIDsAndUserIDParams{
			UserID: userID,
			TagIds: []uuid.UUID{tagID},
		})
		if txErr != nil {
			return txErr
		}
		if len(lockedIDs) == 0 {
			return ErrTagNotFound
		}
		if _, txErr = q.UnlinkTagsFromBookmarks(ctx, db.UnlinkTagsFromBookmarksParams{
			BookmarkIds: lockedIDs,
			TagIds:      []uuid.UUID{tagID},
		}); txErr != nil {
			return txErr
		}
		return q.TouchBookmarksUpdatedAt(ctx, db.TouchBookmarksUpdatedAtParams{
			UserID: userID,
			Ids:    lockedIDs,
		})
	})
}

func managedTagFromRow(r db.GetManagedTagByIDAndUserIDRow) ManagedTag {
	return ManagedTag{
		ID:            r.ID,
		Name:          r.Name,
		BookmarkCount: r.BookmarkCount,
		CreatedAt:     r.CreatedAt.Time,
		UpdatedAt:     r.UpdatedAt.Time,
	}
}

func dedupeUUIDs(ids []uuid.UUID) []uuid.UUID {
	seen := make(map[uuid.UUID]struct{}, len(ids))
	out := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}
