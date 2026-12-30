package service

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	db "github.com/travail/vellichor/backend/internal/db/sqlc"
	"github.com/travail/vellichor/backend/internal/repository"
)

// TagService implements tag listing operations.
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
