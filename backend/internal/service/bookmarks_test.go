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
	"github.com/travail/vellichor/backend/internal/repository"
)

type fakeBookmarkRepo struct {
	db.Querier
	txCalled bool

	getOrCreatePageFn      func(ctx context.Context, arg db.GetOrCreatePageParams) (db.Page, error)
	createBookmarkFn       func(ctx context.Context, arg db.CreateBookmarkParams) (db.Bookmark, error)
	getBookmarkIDFn        func(ctx context.Context, arg db.GetBookmarkIDByUserIDAndPageIDParams) (uuid.UUID, error)
	getBookmarkIDByURLsFn  func(ctx context.Context, arg db.GetBookmarkIDByUserIDAndURLsParams) (uuid.UUID, error)
	requestPageMetaRefFn   func(ctx context.Context, arg db.RequestPageMetaRefreshParams) (db.Page, error)
	getOrCreateTagsFn      func(ctx context.Context, arg db.GetOrCreateTagsParams) ([]db.GetOrCreateTagsRow, error)
	createBookmarkTagsFn   func(ctx context.Context, arg db.CreateBookmarkTagsParams) error
	deleteBookmarkTagsFn   func(ctx context.Context, arg db.DeleteBookmarkTagsParams) error
	getTagsByBookmarkIDFn  func(ctx context.Context, bookmarkID uuid.UUID) ([]db.Tag, error)
	getForUpdateFn         func(ctx context.Context, arg db.GetBookmarkWithPageByIDAndUserIDForUpdateParams) (db.GetBookmarkWithPageByIDAndUserIDForUpdateRow, error)
	getByURLForUpdateFn    func(ctx context.Context, arg db.GetBookmarkWithPageByUserIDAndURLForUpdateParams) (db.GetBookmarkWithPageByUserIDAndURLForUpdateRow, error)
	getByURLsForUpdateFn   func(ctx context.Context, arg db.GetBookmarkWithPageByUserIDAndURLsForUpdateParams) (db.GetBookmarkWithPageByUserIDAndURLsForUpdateRow, error)
	updateBookmarkFn       func(ctx context.Context, arg db.UpdateBookmarkRateNoteAndVisibilityParams) (pgtype.Timestamptz, error)
	deleteBookmarkFn       func(ctx context.Context, arg db.DeleteBookmarkByIDAndUserIDParams) (int64, error)
	getUserByNameFn        func(ctx context.Context, name string) (db.User, error)
	countPublicFn          func(ctx context.Context, userID uuid.UUID) (int64, error)
	listPublicFn           func(ctx context.Context, arg db.ListPublicBookmarksWithPageByUserIDParams) ([]db.ListPublicBookmarksWithPageByUserIDRow, error)
	listFirstExportFn      func(ctx context.Context, arg db.ListFirstBookmarksForExportByUserIDParams) ([]db.ListFirstBookmarksForExportByUserIDRow, error)
	listNextExportFn       func(ctx context.Context, arg db.ListNextBookmarksForExportByUserIDParams) ([]db.ListNextBookmarksForExportByUserIDRow, error)
	getTagsByBookmarkIDsFn func(ctx context.Context, ids []uuid.UUID) ([]db.GetTagsByBookmarkIDsRow, error)
}

func (f *fakeBookmarkRepo) WithinTx(ctx context.Context, fn func(q db.Querier) error) error {
	f.txCalled = true
	return fn(f)
}

func (f *fakeBookmarkRepo) GetOrCreatePage(ctx context.Context, arg db.GetOrCreatePageParams) (db.Page, error) {
	if f.getOrCreatePageFn != nil {
		return f.getOrCreatePageFn(ctx, arg)
	}
	return db.Page{ID: arg.ID, Url: arg.Url, MetaStatus: "pending"}, nil
}

func (f *fakeBookmarkRepo) CreateBookmark(ctx context.Context, arg db.CreateBookmarkParams) (db.Bookmark, error) {
	if f.createBookmarkFn != nil {
		return f.createBookmarkFn(ctx, arg)
	}
	return db.Bookmark{ID: arg.ID, UserID: arg.UserID, PageID: arg.PageID, Rate: arg.Rate, Note: arg.Note, IsPublic: arg.IsPublic}, nil
}

func (f *fakeBookmarkRepo) GetBookmarkIDByUserIDAndPageID(ctx context.Context, arg db.GetBookmarkIDByUserIDAndPageIDParams) (uuid.UUID, error) {
	if f.getBookmarkIDFn != nil {
		return f.getBookmarkIDFn(ctx, arg)
	}
	return uuid.Nil, pgx.ErrNoRows
}

func (f *fakeBookmarkRepo) GetBookmarkIDByUserIDAndURLs(ctx context.Context, arg db.GetBookmarkIDByUserIDAndURLsParams) (uuid.UUID, error) {
	if f.getBookmarkIDByURLsFn != nil {
		return f.getBookmarkIDByURLsFn(ctx, arg)
	}
	return uuid.Nil, pgx.ErrNoRows
}

func (f *fakeBookmarkRepo) RequestPageMetaRefresh(ctx context.Context, arg db.RequestPageMetaRefreshParams) (db.Page, error) {
	if f.requestPageMetaRefFn != nil {
		return f.requestPageMetaRefFn(ctx, arg)
	}
	return db.Page{}, pgx.ErrNoRows
}

func (f *fakeBookmarkRepo) GetOrCreateTags(ctx context.Context, arg db.GetOrCreateTagsParams) ([]db.GetOrCreateTagsRow, error) {
	if f.getOrCreateTagsFn != nil {
		return f.getOrCreateTagsFn(ctx, arg)
	}
	rows := make([]db.GetOrCreateTagsRow, len(arg.Names))
	for i, name := range arg.Names {
		rows[i] = db.GetOrCreateTagsRow{ID: arg.Ids[i], Name: name}
	}
	return rows, nil
}

func (f *fakeBookmarkRepo) CreateBookmarkTags(ctx context.Context, arg db.CreateBookmarkTagsParams) error {
	if f.createBookmarkTagsFn != nil {
		return f.createBookmarkTagsFn(ctx, arg)
	}
	return nil
}

func (f *fakeBookmarkRepo) DeleteBookmarkTags(ctx context.Context, arg db.DeleteBookmarkTagsParams) error {
	if f.deleteBookmarkTagsFn != nil {
		return f.deleteBookmarkTagsFn(ctx, arg)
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

func (f *fakeBookmarkRepo) GetBookmarkWithPageByUserIDAndURLsForUpdate(ctx context.Context, arg db.GetBookmarkWithPageByUserIDAndURLsForUpdateParams) (db.GetBookmarkWithPageByUserIDAndURLsForUpdateRow, error) {
	if f.getByURLsForUpdateFn != nil {
		return f.getByURLsForUpdateFn(ctx, arg)
	}
	if f.getByURLForUpdateFn != nil {
		for _, u := range arg.Urls {
			row, err := f.getByURLForUpdateFn(ctx, db.GetBookmarkWithPageByUserIDAndURLForUpdateParams{
				UserID: arg.UserID,
				Url:    u,
			})
			if err == nil {
				return db.GetBookmarkWithPageByUserIDAndURLsForUpdateRow(row), nil
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return db.GetBookmarkWithPageByUserIDAndURLsForUpdateRow{}, err
			}
		}
	}
	return db.GetBookmarkWithPageByUserIDAndURLsForUpdateRow{}, pgx.ErrNoRows
}

func (f *fakeBookmarkRepo) GetBookmarkWithPageByUserIDAndURLForUpdate(ctx context.Context, arg db.GetBookmarkWithPageByUserIDAndURLForUpdateParams) (db.GetBookmarkWithPageByUserIDAndURLForUpdateRow, error) {
	if f.getByURLForUpdateFn != nil {
		return f.getByURLForUpdateFn(ctx, arg)
	}
	return db.GetBookmarkWithPageByUserIDAndURLForUpdateRow{}, pgx.ErrNoRows
}

func (f *fakeBookmarkRepo) UpdateBookmarkRateNoteAndVisibility(ctx context.Context, arg db.UpdateBookmarkRateNoteAndVisibilityParams) (pgtype.Timestamptz, error) {
	if f.updateBookmarkFn != nil {
		return f.updateBookmarkFn(ctx, arg)
	}
	return pgtype.Timestamptz{Time: time.Now(), Valid: true}, nil
}

func (f *fakeBookmarkRepo) DeleteBookmarkByIDAndUserID(ctx context.Context, arg db.DeleteBookmarkByIDAndUserIDParams) (int64, error) {
	if f.deleteBookmarkFn != nil {
		return f.deleteBookmarkFn(ctx, arg)
	}
	return 1, nil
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

func (f *fakeBookmarkRepo) ListFirstBookmarksForExportByUserID(ctx context.Context, arg db.ListFirstBookmarksForExportByUserIDParams) ([]db.ListFirstBookmarksForExportByUserIDRow, error) {
	if f.listFirstExportFn != nil {
		return f.listFirstExportFn(ctx, arg)
	}
	return nil, nil
}

func (f *fakeBookmarkRepo) ListNextBookmarksForExportByUserID(ctx context.Context, arg db.ListNextBookmarksForExportByUserIDParams) ([]db.ListNextBookmarksForExportByUserIDRow, error) {
	if f.listNextExportFn != nil {
		return f.listNextExportFn(ctx, arg)
	}
	return nil, nil
}

func (f *fakeBookmarkRepo) GetTagsByBookmarkIDs(ctx context.Context, ids []uuid.UUID) ([]db.GetTagsByBookmarkIDsRow, error) {
	if f.getTagsByBookmarkIDsFn != nil {
		return f.getTagsByBookmarkIDsFn(ctx, ids)
	}
	return nil, nil
}

func TestBookmarkServiceCreateTagsBulkAndPreservesRepoOrder(t *testing.T) {
	var passedNames []string
	var getTagsCalls int
	var notified bool
	// Intentionally return a custom order to verify Create trusts the DB collation
	// order returned by GetOrCreateTags instead of re-sorting in Go.
	returnedOrder := []string{"alpha", "beta", "zeta"}
	repo := &fakeBookmarkRepo{
		getOrCreateTagsFn: func(ctx context.Context, arg db.GetOrCreateTagsParams) ([]db.GetOrCreateTagsRow, error) {
			passedNames = arg.Names
			return []db.GetOrCreateTagsRow{
				{ID: arg.Ids[1], Name: returnedOrder[1]},
				{ID: arg.Ids[0], Name: returnedOrder[0]},
				{ID: arg.Ids[2], Name: returnedOrder[2]},
			}, nil
		},
		getTagsByBookmarkIDFn: func(ctx context.Context, bookmarkID uuid.UUID) ([]db.Tag, error) {
			getTagsCalls++
			return nil, nil
		},
	}

	svc := NewBookmarkService(repo, WithPageMetaNotifier(func() { notified = true }))
	u, _ := url.Parse("https://example.com")
	got, err := svc.Create(context.Background(), uuid.New(), BookmarkInput{
		URL:  *u,
		Tags: []string{"zeta", " alpha ", "alpha", "beta"},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if !repo.txCalled {
		t.Errorf("expected WithinTx to be called")
	}
	if !notified {
		t.Errorf("expected metadata worker notifier to be called")
	}
	if got.Page.MetaStatus != "pending" {
		t.Errorf("MetaStatus = %q, want pending", got.Page.MetaStatus)
	}
	if getTagsCalls != 0 {
		t.Errorf("GetTagsByBookmarkID called %d times, want 0", getTagsCalls)
	}
	if wantPassed := []string{"alpha", "beta", "zeta"}; !slices.Equal(passedNames, wantPassed) {
		t.Errorf("passed tag names = %v, want %v", passedNames, wantPassed)
	}
	gotNames := make([]string, len(got.Tags))
	for i, tag := range got.Tags {
		gotNames[i] = tag.Name
	}
	if wantReturned := []string{"beta", "alpha", "zeta"}; !slices.Equal(gotNames, wantReturned) {
		t.Errorf("returned tag order = %v, want %v (repo order preserved)", gotNames, wantReturned)
	}
}

func TestBookmarkServiceUpdateTagBranches(t *testing.T) {
	u, _ := url.Parse("https://example.com/original")
	keepID := uuid.New()
	dropID := uuid.New()

	tests := []struct {
		name             string
		current          []db.Tag
		wantInput        []string
		wantGetTagsCalls int
		wantDelete       bool
		wantUpsert       bool
	}{
		{
			name:             "remove only does not re-query",
			current:          []db.Tag{{ID: keepID, Name: "keep"}, {ID: dropID, Name: "drop"}},
			wantInput:        []string{"keep"},
			wantGetTagsCalls: 1,
			wantDelete:       true,
			wantUpsert:       false,
		},
		{
			name:             "replace all does not re-query",
			current:          []db.Tag{{ID: dropID, Name: "drop"}},
			wantInput:        []string{"new1", "new2"},
			wantGetTagsCalls: 1,
			wantDelete:       true,
			wantUpsert:       true,
		},
		{
			name:             "keep and add re-queries once for DB collation merge",
			current:          []db.Tag{{ID: keepID, Name: "keep"}},
			wantInput:        []string{"keep", "new1"},
			wantGetTagsCalls: 2,
			wantDelete:       false,
			wantUpsert:       true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var getTagsCalls int
			var deleteCalled, upsertCalled, linkCalled bool
			repo := &fakeBookmarkRepo{
				getForUpdateFn: func(ctx context.Context, arg db.GetBookmarkWithPageByIDAndUserIDForUpdateParams) (db.GetBookmarkWithPageByIDAndUserIDForUpdateRow, error) {
					return db.GetBookmarkWithPageByIDAndUserIDForUpdateRow{
						BookmarkID: arg.ID,
						PageUrl:    u.String(),
					}, nil
				},
				getTagsByBookmarkIDFn: func(ctx context.Context, bookmarkID uuid.UUID) ([]db.Tag, error) {
					getTagsCalls++
					return tt.current, nil
				},
				deleteBookmarkTagsFn: func(ctx context.Context, arg db.DeleteBookmarkTagsParams) error {
					deleteCalled = true
					return nil
				},
				getOrCreateTagsFn: func(ctx context.Context, arg db.GetOrCreateTagsParams) ([]db.GetOrCreateTagsRow, error) {
					upsertCalled = true
					rows := make([]db.GetOrCreateTagsRow, len(arg.Names))
					for i, name := range arg.Names {
						rows[i] = db.GetOrCreateTagsRow{ID: arg.Ids[i], Name: name}
					}
					return rows, nil
				},
				createBookmarkTagsFn: func(ctx context.Context, arg db.CreateBookmarkTagsParams) error {
					linkCalled = true
					return nil
				},
			}

			svc := NewBookmarkService(repo)
			if _, err := svc.Update(context.Background(), uuid.New(), uuid.New(), BookmarkInput{URL: *u, Tags: tt.wantInput}); err != nil {
				t.Fatalf("Update: %v", err)
			}
			if getTagsCalls != tt.wantGetTagsCalls {
				t.Errorf("GetTagsByBookmarkID calls = %d, want %d", getTagsCalls, tt.wantGetTagsCalls)
			}
			if deleteCalled != tt.wantDelete {
				t.Errorf("deleteCalled = %v, want %v", deleteCalled, tt.wantDelete)
			}
			if upsertCalled != tt.wantUpsert || linkCalled != tt.wantUpsert {
				t.Errorf("upsertCalled=%v linkCalled=%v, want %v", upsertCalled, linkCalled, tt.wantUpsert)
			}
		})
	}
}

func TestBookmarkServiceDeleteWithoutTx(t *testing.T) {
	t.Run("deletes directly without transaction", func(t *testing.T) {
		repo := &fakeBookmarkRepo{
			deleteBookmarkFn: func(ctx context.Context, arg db.DeleteBookmarkByIDAndUserIDParams) (int64, error) {
				return 1, nil
			},
		}
		svc := NewBookmarkService(repo)
		if err := svc.Delete(context.Background(), uuid.New(), uuid.New()); err != nil {
			t.Fatalf("Delete: %v", err)
		}
		if repo.txCalled {
			t.Errorf("expected Delete not to start a transaction")
		}
	})

	t.Run("returns ErrBookmarkNotFound when zero rows deleted", func(t *testing.T) {
		repo := &fakeBookmarkRepo{
			deleteBookmarkFn: func(ctx context.Context, arg db.DeleteBookmarkByIDAndUserIDParams) (int64, error) {
				return 0, nil
			},
		}
		svc := NewBookmarkService(repo)
		if err := svc.Delete(context.Background(), uuid.New(), uuid.New()); !errors.Is(err, ErrBookmarkNotFound) {
			t.Fatalf("err = %v, want ErrBookmarkNotFound", err)
		}
	})
}

func TestBookmarkServiceCreateDuplicateReturnsAlreadyExistsWithoutNotify(t *testing.T) {
	t.Run("returns existing bookmark ID when lookup succeeds", func(t *testing.T) {
		notified := false
		existingID := uuid.New()
		repo := &fakeBookmarkRepo{
			createBookmarkFn: func(ctx context.Context, arg db.CreateBookmarkParams) (db.Bookmark, error) {
				return db.Bookmark{}, &pgconn.PgError{Code: "23505", ConstraintName: repository.BookmarksUserPageKey}
			},
			getBookmarkIDFn: func(ctx context.Context, arg db.GetBookmarkIDByUserIDAndPageIDParams) (uuid.UUID, error) {
				return existingID, nil
			},
		}
		svc := NewBookmarkService(repo, WithPageMetaNotifier(func() { notified = true }))
		u, _ := url.Parse("https://example.com")
		_, err := svc.Create(context.Background(), uuid.New(), BookmarkInput{URL: *u})
		if !errors.Is(err, ErrBookmarkAlreadyExists) {
			t.Fatalf("err = %v, want ErrBookmarkAlreadyExists", err)
		}
		var dupErr *BookmarkAlreadyExistsError
		if !errors.As(err, &dupErr) || dupErr.ExistingBookmarkID != existingID {
			t.Fatalf("err = %#v, want BookmarkAlreadyExistsError with ID %v", err, existingID)
		}
		if notified {
			t.Errorf("notifier must not be called when CreateBookmark fails with conflict")
		}
	})

	t.Run("falls back to ErrBookmarkAlreadyExists when lookup returns ErrNoRows", func(t *testing.T) {
		repo := &fakeBookmarkRepo{
			createBookmarkFn: func(ctx context.Context, arg db.CreateBookmarkParams) (db.Bookmark, error) {
				return db.Bookmark{}, &pgconn.PgError{Code: "23505", ConstraintName: repository.BookmarksUserPageKey}
			},
		}
		svc := NewBookmarkService(repo)
		u, _ := url.Parse("https://example.com")
		_, err := svc.Create(context.Background(), uuid.New(), BookmarkInput{URL: *u})
		if !errors.Is(err, ErrBookmarkAlreadyExists) {
			t.Fatalf("err = %v, want ErrBookmarkAlreadyExists", err)
		}
		var dupErr *BookmarkAlreadyExistsError
		if errors.As(err, &dupErr) {
			t.Fatalf("err = %#v, want plain ErrBookmarkAlreadyExists without ID", err)
		}
	})
}

func TestBookmarkServiceCreateLegacyDuplicateAndError(t *testing.T) {
	t.Run("returns existing bookmark ID without opening tx when candidate URL matches", func(t *testing.T) {
		for _, tc := range []struct {
			name    string
			raw     string
			wantURL string
		}{
			{name: "trailing slash", raw: "https://example.com/a/", wantURL: "https://example.com/a/"},
			{name: "trailing slash absent vs stored slash", raw: "https://example.com/a", wantURL: "https://example.com/a/"},
			{name: "root without slash vs stored slash", raw: "https://example.com", wantURL: "https://example.com/"},
			{name: "root with slash vs stored without slash", raw: "https://example.com/", wantURL: "https://example.com"},
			{name: "tracking param", raw: "HTTPS://EXAMPLE.COM/a?utm_source=x#frag", wantURL: "https://example.com/a?utm_source=x"},
			{name: "tracking param vs stored slash", raw: "https://example.com/a?utm_source=x", wantURL: "https://example.com/a/"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				existingID := uuid.New()
				notified := false
				var lookedUp []string
				repo := &fakeBookmarkRepo{
					getBookmarkIDByURLsFn: func(ctx context.Context, arg db.GetBookmarkIDByUserIDAndURLsParams) (uuid.UUID, error) {
						lookedUp = arg.Urls
						return existingID, nil
					},
				}
				svc := NewBookmarkService(repo, WithPageMetaNotifier(func() { notified = true }))
				u, _ := url.Parse(tc.raw)
				_, err := svc.Create(context.Background(), uuid.New(), BookmarkInput{URL: *u})
				if !slices.Contains(lookedUp, tc.wantURL) {
					t.Errorf("looked up urls = %v, want to contain %q", lookedUp, tc.wantURL)
				}
				if repo.txCalled {
					t.Errorf("WithinTx must not be called when candidate URL matches")
				}
				if notified {
					t.Errorf("notifier must not be called when candidate URL matches")
				}
				var dupErr *BookmarkAlreadyExistsError
				if !errors.As(err, &dupErr) || dupErr.ExistingBookmarkID != existingID {
					t.Fatalf("err = %#v, want BookmarkAlreadyExistsError with ID %v", err, existingID)
				}
			})
		}
	})

	t.Run("propagates non-ErrNoRows lookup error", func(t *testing.T) {
		dbErr := errors.New("db unavailable")
		repo := &fakeBookmarkRepo{
			getBookmarkIDByURLsFn: func(ctx context.Context, arg db.GetBookmarkIDByUserIDAndURLsParams) (uuid.UUID, error) {
				return uuid.Nil, dbErr
			},
		}
		svc := NewBookmarkService(repo)
		u, _ := url.Parse("https://example.com/a/")
		_, err := svc.Create(context.Background(), uuid.New(), BookmarkInput{URL: *u})
		if !errors.Is(err, dbErr) {
			t.Fatalf("err = %v, want %v", err, dbErr)
		}
		if repo.txCalled {
			t.Errorf("WithinTx must not be called when candidate lookup fails")
		}
	})
}

func TestBookmarkServiceUpdateLegacyURLCompatible(t *testing.T) {
	for _, tc := range []struct {
		name   string
		stored string
		input  string
	}{
		{name: "case and fragment difference", stored: "https://example.com/a/", input: "HTTPS://EXAMPLE.COM/a/#frag"},
		{name: "stored slash vs input without slash", stored: "https://example.com/a/", input: "https://example.com/a"},
		{name: "stored without slash vs input with slash", stored: "https://example.com/a", input: "https://example.com/a/"},
		{name: "root without slash vs input with slash", stored: "https://example.com", input: "https://example.com/"},
		{name: "root with slash vs input without slash", stored: "https://example.com/", input: "https://example.com"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := &fakeBookmarkRepo{
				getForUpdateFn: func(ctx context.Context, arg db.GetBookmarkWithPageByIDAndUserIDForUpdateParams) (db.GetBookmarkWithPageByIDAndUserIDForUpdateRow, error) {
					return db.GetBookmarkWithPageByIDAndUserIDForUpdateRow{
						BookmarkID: arg.ID,
						PageUrl:    tc.stored,
					}, nil
				},
			}
			svc := NewBookmarkService(repo)
			u, _ := url.Parse(tc.input)
			if _, err := svc.Update(context.Background(), uuid.New(), uuid.New(), BookmarkInput{URL: *u}); err != nil {
				t.Fatalf("Update stored=%q input=%q failed: %v", tc.stored, tc.input, err)
			}
		})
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
			now := time.Now()
			return []db.ListPublicBookmarksWithPageByUserIDRow{{
				BookmarkID:        bid,
				Note:              pgtype.Text{String: "secret", Valid: true},
				IsPublic:          true,
				ReadAt:            pgtype.Timestamptz{Time: now, Valid: true},
				ArchivedAt:        pgtype.Timestamptz{Time: now, Valid: true},
				IsPinned:          true,
				BookmarkCreatedAt: pgtype.Timestamptz{Time: now, Valid: true},
				BookmarkUpdatedAt: pgtype.Timestamptz{Time: now, Valid: true},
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
	if len(res.Items) != 1 || res.Items[0].Note != nil || res.Items[0].ReadAt != nil || res.Items[0].ArchivedAt != nil || res.Items[0].IsPinned {
		t.Errorf("expected note and status fields to be omitted, got %+v", res.Items)
	}
}
