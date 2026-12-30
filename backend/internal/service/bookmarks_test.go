package service

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	db "github.com/travail/vellichor/backend/internal/db/sqlc"
	"github.com/travail/vellichor/backend/internal/pagemeta"
	"github.com/travail/vellichor/backend/internal/repository"
)

type fakeBookmarkRepo struct {
	db.Querier
	txCalled bool

	getPageByURLFn          func(ctx context.Context, url string) (db.Page, error)
	getOrCreatePageFn       func(ctx context.Context, arg db.GetOrCreatePageParams) (db.Page, error)
	createBookmarkFn        func(ctx context.Context, arg db.CreateBookmarkParams) (db.Bookmark, error)
	updatePageMetaIfEmptyFn func(ctx context.Context, arg db.UpdatePageMetaIfEmptyParams) (db.Page, error)
	getOrCreateTagFn        func(ctx context.Context, arg db.GetOrCreateTagParams) (db.Tag, error)
	createBookmarkTagFn     func(ctx context.Context, arg db.CreateBookmarkTagParams) error
	getTagsByBookmarkIDFn   func(ctx context.Context, bookmarkID uuid.UUID) ([]db.Tag, error)
	getForUpdateFn          func(ctx context.Context, arg db.GetBookmarkWithPageByIDAndUserIDForUpdateParams) (db.GetBookmarkWithPageByIDAndUserIDForUpdateRow, error)
	deleteBookmarkFn        func(ctx context.Context, arg db.DeleteBookmarkByIDAndUserIDParams) error
	getUserByNameFn         func(ctx context.Context, name string) (db.User, error)
	countPublicFn           func(ctx context.Context, userID uuid.UUID) (int64, error)
	listPublicFn            func(ctx context.Context, arg db.ListPublicBookmarksWithPageByUserIDParams) ([]db.ListPublicBookmarksWithPageByUserIDRow, error)
	getTagsByBookmarkIDsFn  func(ctx context.Context, ids []uuid.UUID) ([]db.GetTagsByBookmarkIDsRow, error)
}

func (f *fakeBookmarkRepo) WithinTx(ctx context.Context, fn func(q db.Querier) error) error {
	f.txCalled = true
	return fn(f)
}

func (f *fakeBookmarkRepo) GetPageByURL(ctx context.Context, url string) (db.Page, error) {
	if f.getPageByURLFn != nil {
		return f.getPageByURLFn(ctx, url)
	}
	return db.Page{}, pgx.ErrNoRows
}

func (f *fakeBookmarkRepo) GetOrCreatePage(ctx context.Context, arg db.GetOrCreatePageParams) (db.Page, error) {
	if f.getOrCreatePageFn != nil {
		return f.getOrCreatePageFn(ctx, arg)
	}
	return db.Page{ID: arg.ID, Url: arg.Url}, nil
}

func (f *fakeBookmarkRepo) CreateBookmark(ctx context.Context, arg db.CreateBookmarkParams) (db.Bookmark, error) {
	if f.createBookmarkFn != nil {
		return f.createBookmarkFn(ctx, arg)
	}
	return db.Bookmark{ID: arg.ID, UserID: arg.UserID, PageID: arg.PageID, Rate: arg.Rate, Note: arg.Note, IsPublic: arg.IsPublic}, nil
}

func (f *fakeBookmarkRepo) UpdatePageMetaIfEmpty(ctx context.Context, arg db.UpdatePageMetaIfEmptyParams) (db.Page, error) {
	if f.updatePageMetaIfEmptyFn != nil {
		return f.updatePageMetaIfEmptyFn(ctx, arg)
	}
	return db.Page{ID: arg.ID, Title: arg.Title, Description: arg.Description, FaviconUrl: arg.FaviconUrl}, nil
}

func (f *fakeBookmarkRepo) GetOrCreateTag(ctx context.Context, arg db.GetOrCreateTagParams) (db.Tag, error) {
	if f.getOrCreateTagFn != nil {
		return f.getOrCreateTagFn(ctx, arg)
	}
	return db.Tag{ID: arg.ID, Name: arg.Name}, nil
}

func (f *fakeBookmarkRepo) CreateBookmarkTag(ctx context.Context, arg db.CreateBookmarkTagParams) error {
	if f.createBookmarkTagFn != nil {
		return f.createBookmarkTagFn(ctx, arg)
	}
	return nil
}

func (f *fakeBookmarkRepo) GetTagsByBookmarkID(ctx context.Context, bookmarkID uuid.UUID) ([]db.Tag, error) {
	if f.getTagsByBookmarkIDFn != nil {
		return f.getTagsByBookmarkIDFn(ctx, bookmarkID)
	}
	return nil, nil
}

func (f *fakeBookmarkRepo) GetBookmarkWithPageByIDAndUserIDForUpdate(ctx context.Context, arg db.GetBookmarkWithPageByIDAndUserIDForUpdateParams) (db.GetBookmarkWithPageByIDAndUserIDForUpdateRow, error) {
	if f.getForUpdateFn != nil {
		return f.getForUpdateFn(ctx, arg)
	}
	return db.GetBookmarkWithPageByIDAndUserIDForUpdateRow{}, pgx.ErrNoRows
}

func (f *fakeBookmarkRepo) DeleteBookmarkByIDAndUserID(ctx context.Context, arg db.DeleteBookmarkByIDAndUserIDParams) error {
	if f.deleteBookmarkFn != nil {
		return f.deleteBookmarkFn(ctx, arg)
	}
	return nil
}

func (f *fakeBookmarkRepo) GetUserByName(ctx context.Context, name string) (db.User, error) {
	if f.getUserByNameFn != nil {
		return f.getUserByNameFn(ctx, name)
	}
	return db.User{}, pgx.ErrNoRows
}

func (f *fakeBookmarkRepo) CountPublicBookmarksByUserID(ctx context.Context, userID uuid.UUID) (int64, error) {
	if f.countPublicFn != nil {
		return f.countPublicFn(ctx, userID)
	}
	return 0, nil
}

func (f *fakeBookmarkRepo) ListPublicBookmarksWithPageByUserID(ctx context.Context, arg db.ListPublicBookmarksWithPageByUserIDParams) ([]db.ListPublicBookmarksWithPageByUserIDRow, error) {
	if f.listPublicFn != nil {
		return f.listPublicFn(ctx, arg)
	}
	return nil, nil
}

func (f *fakeBookmarkRepo) GetTagsByBookmarkIDs(ctx context.Context, ids []uuid.UUID) ([]db.GetTagsByBookmarkIDsRow, error) {
	if f.getTagsByBookmarkIDsFn != nil {
		return f.getTagsByBookmarkIDsFn(ctx, ids)
	}
	return nil, nil
}

type staticFetcher struct {
	meta pagemeta.Meta
	err  error
}

func (s staticFetcher) Fetch(ctx context.Context, u *url.URL) (pagemeta.Meta, error) {
	return s.meta, s.err
}

func TestBookmarkServiceCreateTagsSortedAndMetaApplied(t *testing.T) {
	var createdTagOrder []string
	var metaUpdated bool
	repo := &fakeBookmarkRepo{
		getOrCreateTagFn: func(ctx context.Context, arg db.GetOrCreateTagParams) (db.Tag, error) {
			createdTagOrder = append(createdTagOrder, arg.Name)
			return db.Tag{ID: arg.ID, Name: arg.Name}, nil
		},
		updatePageMetaIfEmptyFn: func(ctx context.Context, arg db.UpdatePageMetaIfEmptyParams) (db.Page, error) {
			metaUpdated = true
			return db.Page{ID: arg.ID, Url: "https://example.com", Title: arg.Title}, nil
		},
	}

	svc := NewBookmarkService(repo, WithPageMetaFetcher(staticFetcher{meta: pagemeta.Meta{Title: "Example"}}))
	u, _ := url.Parse("https://example.com")
	_, err := svc.Create(context.Background(), uuid.New(), BookmarkInput{
		URL:  *u,
		Tags: []string{"zeta", " alpha ", "alpha", "beta"},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if !repo.txCalled {
		t.Errorf("expected WithinTx to be called")
	}
	if !metaUpdated {
		t.Errorf("expected page metadata update to run")
	}
	want := []string{"alpha", "beta", "zeta"}
	if !slices.Equal(createdTagOrder, want) {
		t.Errorf("tag order = %v, want %v", createdTagOrder, want)
	}
}

func TestBookmarkServiceCreateDuplicateReturnsAlreadyExistsWithoutMetaUpdate(t *testing.T) {
	metaUpdated := false
	repo := &fakeBookmarkRepo{
		createBookmarkFn: func(ctx context.Context, arg db.CreateBookmarkParams) (db.Bookmark, error) {
			return db.Bookmark{}, &pgconn.PgError{Code: "23505", ConstraintName: repository.BookmarksUserPageKey}
		},
		updatePageMetaIfEmptyFn: func(ctx context.Context, arg db.UpdatePageMetaIfEmptyParams) (db.Page, error) {
			metaUpdated = true
			return db.Page{}, nil
		},
	}
	svc := NewBookmarkService(repo, WithPageMetaFetcher(staticFetcher{meta: pagemeta.Meta{Title: "Example"}}))
	u, _ := url.Parse("https://example.com")
	_, err := svc.Create(context.Background(), uuid.New(), BookmarkInput{URL: *u})
	if !errors.Is(err, ErrBookmarkAlreadyExists) {
		t.Fatalf("err = %v, want ErrBookmarkAlreadyExists", err)
	}
	if metaUpdated {
		t.Errorf("metadata must not be updated when CreateBookmark fails with conflict")
	}
}

func TestBookmarkServiceUpdateURLImmutable(t *testing.T) {
	repo := &fakeBookmarkRepo{
		getForUpdateFn: func(ctx context.Context, arg db.GetBookmarkWithPageByIDAndUserIDForUpdateParams) (db.GetBookmarkWithPageByIDAndUserIDForUpdateRow, error) {
			return db.GetBookmarkWithPageByIDAndUserIDForUpdateRow{
				BookmarkID: arg.ID,
				PageUrl:    "https://example.com/original",
			}, nil
		},
	}
	svc := NewBookmarkService(repo)
	u, _ := url.Parse("https://example.com/changed")
	_, err := svc.Update(context.Background(), uuid.New(), uuid.New(), BookmarkInput{URL: *u})
	if !errors.Is(err, ErrURLImmutable) {
		t.Fatalf("err = %v, want ErrURLImmutable", err)
	}
}

func TestBookmarkServiceListPublicOmitsNote(t *testing.T) {
	uid := uuid.New()
	bid := uuid.New()
	repo := &fakeBookmarkRepo{
		getUserByNameFn: func(ctx context.Context, name string) (db.User, error) {
			return db.User{ID: uid, Name: name}, nil
		},
		countPublicFn: func(ctx context.Context, userID uuid.UUID) (int64, error) { return 1, nil },
		listPublicFn: func(ctx context.Context, arg db.ListPublicBookmarksWithPageByUserIDParams) ([]db.ListPublicBookmarksWithPageByUserIDRow, error) {
			return []db.ListPublicBookmarksWithPageByUserIDRow{{
				BookmarkID:        bid,
				Note:              pgtype.Text{String: "secret", Valid: true},
				IsPublic:          true,
				BookmarkCreatedAt: pgtype.Timestamptz{Time: time.Now(), Valid: true},
				BookmarkUpdatedAt: pgtype.Timestamptz{Time: time.Now(), Valid: true},
				PageID:            uuid.New(),
				PageUrl:           "https://example.com",
			}}, nil
		},
	}
	svc := NewBookmarkService(repo)
	res, err := svc.ListPublic(context.Background(), ListPublicBookmarksParams{Username: "alice", Page: 1, Limit: 20})
	if err != nil {
		t.Fatalf("ListPublic: %v", err)
	}
	if len(res.Items) != 1 || res.Items[0].Note != nil {
		t.Errorf("expected note to be omitted, got %+v", res.Items)
	}
}
