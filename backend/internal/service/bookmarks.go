package service

import (
	"context"
	"fmt"
	"math"
	"net/url"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	db "github.com/travail/vellichor/backend/internal/db/sqlc"
	"github.com/travail/vellichor/backend/internal/pagemeta"
	"github.com/travail/vellichor/backend/internal/repository"
)

// BookmarkService implements bookmark creation, updates, deletion, listing, and export.
type BookmarkService struct {
	repo repository.BookmarkRepository
	meta pagemeta.Fetcher
}

// BookmarkOption configures optional behavior of BookmarkService.
type BookmarkOption func(*BookmarkService)

// WithPageMetaFetcher enables fetching title, description and favicon for new pages.
func WithPageMetaFetcher(f pagemeta.Fetcher) BookmarkOption {
	return func(s *BookmarkService) { s.meta = f }
}

// NewBookmarkService creates a BookmarkService.
func NewBookmarkService(repo repository.BookmarkRepository, opts ...BookmarkOption) *BookmarkService {
	s := &BookmarkService{repo: repo}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

type bookmarkRow struct {
	bookmarkID uuid.UUID
	rate       pgtype.Int2
	note       pgtype.Text
	isPublic   bool
	createdAt  pgtype.Timestamptz
	updatedAt  pgtype.Timestamptz
	page       db.Page
}

type parsedBookmarkInput struct {
	tagNames []string
	note     pgtype.Text
	rate     pgtype.Int2
}

func parseBookmarkInput(req BookmarkInput) (parsedBookmarkInput, error) {
	if len(req.URL.String()) > maxURLLength {
		return parsedBookmarkInput{}, fmt.Errorf("url must be at most %d bytes", maxURLLength)
	}
	tagNames, err := normalizeTagNames(req.Tags)
	if err != nil {
		return parsedBookmarkInput{}, err
	}
	note, err := normalizeNote(req.Note)
	if err != nil {
		return parsedBookmarkInput{}, err
	}
	var rate pgtype.Int2
	if req.Rate != nil {
		rate = pgtype.Int2{Int16: int16(*req.Rate), Valid: true}
	}
	return parsedBookmarkInput{
		tagNames: tagNames,
		note:     note,
		rate:     rate,
	}, nil
}

func resolvePagination(pageNum, limitNum int) (limit, offset int32, ok bool) {
	if pageNum <= 0 {
		pageNum = 1
	}
	if limitNum <= 0 {
		limitNum = 20
	}
	page := int64(pageNum)
	l := int64(limitNum)
	if page-1 > math.MaxInt32/l {
		return 0, 0, false
	}
	return int32(l), int32((page - 1) * l), true
}

func (s *BookmarkService) buildBookmarkList(ctx context.Context, total int64, rows []db.ListBookmarksWithPageByUserIDRow) (BookmarkList, error) {
	res := BookmarkList{Items: []Bookmark{}, Total: int(total)}
	if len(rows) == 0 {
		return res, nil
	}
	ids := make([]uuid.UUID, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.BookmarkID)
	}
	tagsByBookmark, err := s.tagsByBookmarkIDs(ctx, ids)
	if err != nil {
		return BookmarkList{}, err
	}
	for _, r := range rows {
		item, err := rowToDomain(r, tagsByBookmark[r.BookmarkID])
		if err != nil {
			return BookmarkList{}, err
		}
		res.Items = append(res.Items, item)
	}
	return res, nil
}

func (s *BookmarkService) tagsByBookmarkIDs(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID][]Tag, error) {
	rows, err := s.repo.GetTagsByBookmarkIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID][]Tag, len(ids))
	for _, r := range rows {
		out[r.BookmarkID] = append(out[r.BookmarkID], tagToDomain(db.Tag{
			ID:        r.ID,
			Name:      r.Name,
			CreatedAt: r.CreatedAt,
			UpdatedAt: r.UpdatedAt,
		}))
	}
	return out, nil
}

func tagToDomain(tag db.Tag) Tag {
	return Tag{
		ID:        tag.ID,
		Name:      tag.Name,
		CreatedAt: tag.CreatedAt.Time,
		UpdatedAt: tag.UpdatedAt.Time,
	}
}

func tagsToDomain(tags []db.Tag) []Tag {
	items := make([]Tag, 0, len(tags))
	for _, tag := range tags {
		items = append(items, tagToDomain(tag))
	}
	return items
}

func rowToDomain(r db.ListBookmarksWithPageByUserIDRow, tags []Tag) (Bookmark, error) {
	return bookmarkToDomain(bookmarkRow{
		bookmarkID: r.BookmarkID,
		rate:       r.Rate,
		note:       r.Note,
		isPublic:   r.IsPublic,
		createdAt:  r.BookmarkCreatedAt,
		updatedAt:  r.BookmarkUpdatedAt,
		page: db.Page{
			ID:          r.PageID,
			Url:         r.PageUrl,
			Title:       r.PageTitle,
			Description: r.PageDescription,
			FaviconUrl:  r.PageFaviconUrl,
		},
	}, tags)
}

func bookmarkToDomain(r bookmarkRow, tags []Tag) (Bookmark, error) {
	pageURL, err := url.Parse(r.page.Url)
	if err != nil {
		return Bookmark{}, fmt.Errorf("service: stored page URL %q is invalid: %w", r.page.Url, err)
	}
	if tags == nil {
		tags = []Tag{}
	}
	res := Bookmark{
		ID:        r.bookmarkID,
		Page:      pageToDomain(r.page, *pageURL),
		Tags:      tags,
		IsPublic:  r.isPublic,
		CreatedAt: r.createdAt.Time,
		UpdatedAt: r.updatedAt.Time,
	}
	if r.rate.Valid {
		v := int(r.rate.Int16)
		res.Rate = &v
	}
	res.Note = textPtr(r.note)
	return res, nil
}

func pageToDomain(page db.Page, pageURL url.URL) Page {
	res := Page{
		ID:          page.ID,
		URL:         pageURL,
		Title:       textPtr(page.Title),
		Description: textPtr(page.Description),
	}
	if page.FaviconUrl.Valid {
		if u, err := url.Parse(page.FaviconUrl.String); err == nil {
			res.FaviconURL = u
		}
	}
	return res
}

func textPtr(t pgtype.Text) *string {
	if !t.Valid {
		return nil
	}
	v := t.String
	return &v
}
