package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	db "github.com/travail/vellichor/backend/internal/db/sqlc"
	"github.com/travail/vellichor/backend/internal/repository"
)

func TestBookmarkServiceImportHTMLAndSanitization(t *testing.T) {
	userID := uuid.New()
	var created []db.CreateBookmarkParams
	notifyCount := 0

	repo := &fakeBookmarkRepo{
		createBookmarkFn: func(ctx context.Context, arg db.CreateBookmarkParams) (db.Bookmark, error) {
			created = append(created, arg)
			return db.Bookmark{ID: arg.ID, UserID: arg.UserID, PageID: arg.PageID}, nil
		},
	}
	svc := NewBookmarkService(repo, WithPageMetaNotifier(func() { notifyCount++ }))

	rawHTML := `<DL><p>
  <DT><H3>Work</H3>
  <DL><p>
    <DT><A HREF="https://example.com/a">  Hello` + "\n\t" + `World` + "\x00" + string([]byte{0xff}) + `  </A>
    <DD>Line 1` + "\n" + `Line 2` + "\x00" + `
    <DT><A HREF="javascript:alert(1)">Bad Scheme</A>
    <DT><A HREF="https://example.com/same-title">https://example.com/same-title</A>
  </DL><p>
</DL><p>`

	res, err := svc.Import(context.Background(), userID, []byte(rawHTML), ImportOptions{
		Filename:    "bookmarks.html",
		Format:      ImportFormatAuto,
		OnDuplicate: DuplicateSkip,
	})
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	if res.Total != 3 || res.Created != 2 || res.Failed != 1 || res.Skipped != 0 || res.Merged != 0 {
		t.Fatalf("unexpected result: %+v", res)
	}
	if notifyCount != 1 {
		t.Errorf("metaNotifier called %d times, want 1", notifyCount)
	}
	if !created[0].CustomTitle.Valid || created[0].CustomTitle.String != "Hello World" {
		t.Errorf("customTitle = %+v, want 'Hello World'", created[0].CustomTitle)
	}
	if !created[0].CustomDescription.Valid || created[0].CustomDescription.String != "Line 1\nLine 2" {
		t.Errorf("customDescription = %+v, want 'Line 1\\nLine 2'", created[0].CustomDescription)
	}
	if created[1].CustomTitle.Valid {
		t.Errorf("expected nil customTitle when title equals URL, got %+v", created[1].CustomTitle)
	}
	if len(res.Errors) != 1 || res.Errors[0].Index != 1 {
		t.Errorf("unexpected errors: %+v", res.Errors)
	}
	if !utf8.ValidString(created[0].CustomTitle.String) {
		t.Errorf("customTitle is not valid UTF-8")
	}
}

func TestBookmarkServiceImportJSONValidationAndDuplicateHandling(t *testing.T) {
	userID := uuid.New()
	existingID := uuid.New()
	existingNote := "existing note"
	var updated db.UpdateBookmarkRateNoteAndVisibilityParams
	var replacedTags []string

	repo := &fakeBookmarkRepo{
		getByURLForUpdateFn: func(ctx context.Context, arg db.GetBookmarkWithPageByUserIDAndURLForUpdateParams) (db.GetBookmarkWithPageByUserIDAndURLForUpdateRow, error) {
			if arg.Url == "https://example.com/exists" {
				return db.GetBookmarkWithPageByUserIDAndURLForUpdateRow{
					BookmarkID: existingID,
					PageUrl:    arg.Url,
					Note:       pgtype.Text{String: existingNote, Valid: true},
					IsPublic:   true,
				}, nil
			}
			return db.GetBookmarkWithPageByUserIDAndURLForUpdateRow{}, pgx.ErrNoRows
		},
		getTagsByBookmarkIDFn: func(ctx context.Context, bookmarkID uuid.UUID) ([]db.Tag, error) {
			return []db.Tag{{ID: uuid.New(), Name: "old-tag"}}, nil
		},
		getOrCreateTagsFn: func(ctx context.Context, arg db.GetOrCreateTagsParams) ([]db.GetOrCreateTagsRow, error) {
			replacedTags = append(replacedTags, arg.Names...)
			rows := make([]db.GetOrCreateTagsRow, len(arg.Names))
			for i, name := range arg.Names {
				rows[i] = db.GetOrCreateTagsRow{ID: arg.Ids[i], Name: name}
			}
			return rows, nil
		},
		updateBookmarkFn: func(ctx context.Context, arg db.UpdateBookmarkRateNoteAndVisibilityParams) (pgtype.Timestamptz, error) {
			updated = arg
			return pgtype.Timestamptz{Valid: true}, nil
		},
	}

	svc := NewBookmarkService(repo)

	badRate := 6
	goodRate := 4
	newNote := "should not overwrite"
	newTitle := "New Custom Title"
	doc := ExportDocument{
		Version: 1,
		Bookmarks: []ExportEntry{
			{
				URL:         "https://example.com/exists",
				CustomTitle: &newTitle,
				Note:        &newNote,
				Rate:        &goodRate,
				IsPublic:    false,
				Tags:        []string{"new-tag"},
			},
			{
				URL:  "https://example.com/bad-rate",
				Rate: &badRate,
			},
		},
	}
	payload, _ := json.Marshal(doc)

	res, err := svc.Import(context.Background(), userID, payload, ImportOptions{
		Format:      ImportFormatJSON,
		OnDuplicate: DuplicateMerge,
	})
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	if res.Total != 2 || res.Merged != 1 || res.Failed != 1 {
		t.Fatalf("unexpected result: %+v", res)
	}
	if updated.Note.String != existingNote {
		t.Errorf("existing note was overwritten: got %q, want %q", updated.Note.String, existingNote)
	}
	if !updated.CustomTitle.Valid || updated.CustomTitle.String != newTitle {
		t.Errorf("customTitle = %+v, want %q", updated.CustomTitle, newTitle)
	}
	if !updated.Rate.Valid || updated.Rate.Int16 != int16(goodRate) {
		t.Errorf("rate = %+v, want %d", updated.Rate, goodRate)
	}
	if !updated.IsPublic {
		t.Errorf("expected isPublic to remain true via logical OR")
	}
	if !slices.Equal(replacedTags, []string{"new-tag"}) {
		t.Errorf("added tags = %v, want [new-tag]", replacedTags)
	}
}

func TestBookmarkServiceImportRetriesAfter23505(t *testing.T) {
	userID := uuid.New()
	calls := 0
	repo := &fakeBookmarkRepo{
		getByURLForUpdateFn: func(ctx context.Context, arg db.GetBookmarkWithPageByUserIDAndURLForUpdateParams) (db.GetBookmarkWithPageByUserIDAndURLForUpdateRow, error) {
			calls++
			if calls == 1 {
				return db.GetBookmarkWithPageByUserIDAndURLForUpdateRow{}, pgx.ErrNoRows
			}
			return db.GetBookmarkWithPageByUserIDAndURLForUpdateRow{
				BookmarkID: uuid.New(),
				PageUrl:    arg.Url,
			}, nil
		},
		createBookmarkFn: func(ctx context.Context, arg db.CreateBookmarkParams) (db.Bookmark, error) {
			return db.Bookmark{}, &pgconn.PgError{Code: "23505", ConstraintName: repository.BookmarksUserPageKey}
		},
	}

	svc := NewBookmarkService(repo)
	res, err := svc.Import(context.Background(), userID, []byte(`<DL><DT><A HREF="https://example.com/race">Race</A></DL>`), ImportOptions{
		Format:      ImportFormatHTML,
		OnDuplicate: DuplicateSkip,
	})
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	if res.Skipped != 1 || res.Created != 0 || res.Failed != 0 || calls != 2 {
		t.Errorf("result = %+v, lookup calls = %d", res, calls)
	}
}

func TestBookmarkServiceImportRejectsUnknownVersionAndTooManyEntries(t *testing.T) {
	svc := NewBookmarkService(&fakeBookmarkRepo{})

	_, err := svc.Import(context.Background(), uuid.New(), []byte(`{"version":2,"bookmarks":[]}`), ImportOptions{Format: ImportFormatJSON})
	if !errors.Is(err, ErrInvalidInput) {
		t.Errorf("expected ErrInvalidInput for version 2, got %v", err)
	}

	for _, payload := range []string{`{"version":1}`, `{"version":1,"bookmarks":null}`} {
		_, err = svc.Import(context.Background(), uuid.New(), []byte(payload), ImportOptions{Format: ImportFormatJSON})
		if !errors.Is(err, ErrInvalidInput) {
			t.Errorf("expected ErrInvalidInput for %s, got %v", payload, err)
		}
	}

	var b strings.Builder
	b.WriteString("<DL>")
	for i := range MaxImportEntries + 1 {
		fmt.Fprintf(&b, `<DT><A HREF="https://example.com/%d">%d</A>`, i, i)
	}
	b.WriteString("</DL>")
	_, err = svc.Import(context.Background(), uuid.New(), []byte(b.String()), ImportOptions{Format: ImportFormatHTML})
	if !errors.Is(err, ErrInvalidInput) {
		t.Errorf("expected ErrInvalidInput for too many entries, got %v", err)
	}
}

func TestBookmarkServiceImportMergeTagLimitIsolated(t *testing.T) {
	existingTags := make([]db.Tag, maxTagsPerBookmark)
	for i := range existingTags {
		existingTags[i] = db.Tag{ID: uuid.New(), Name: fmt.Sprintf("old-%02d", i)}
	}
	repo := &fakeBookmarkRepo{
		getByURLForUpdateFn: func(ctx context.Context, arg db.GetBookmarkWithPageByUserIDAndURLForUpdateParams) (db.GetBookmarkWithPageByUserIDAndURLForUpdateRow, error) {
			return db.GetBookmarkWithPageByUserIDAndURLForUpdateRow{
				BookmarkID: uuid.New(),
				PageUrl:    arg.Url,
			}, nil
		},
		getTagsByBookmarkIDFn: func(ctx context.Context, bookmarkID uuid.UUID) ([]db.Tag, error) {
			return existingTags, nil
		},
	}

	svc := NewBookmarkService(repo)
	res, err := svc.Import(context.Background(), uuid.New(), []byte(`<DL><DT><A HREF="https://example.com/full" TAGS="overflow">Full</A></DL>`), ImportOptions{
		Format:      ImportFormatHTML,
		OnDuplicate: DuplicateMerge,
	})
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	if res.Total != 1 || res.Failed != 1 || res.Merged != 0 {
		t.Fatalf("expected failed=1 when merged tags exceed limit, got %+v", res)
	}
}

func TestBookmarkServiceImportMatchesLegacyUnmigratedURL(t *testing.T) {
	for _, tc := range []struct {
		name     string
		strategy DuplicateStrategy
		wantSkip int
		wantMrg  int
	}{
		{name: "skip", strategy: DuplicateSkip, wantSkip: 1},
		{name: "merge", strategy: DuplicateMerge, wantMrg: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var lookedUp []string
			repo := &fakeBookmarkRepo{
				getByURLsForUpdateFn: func(ctx context.Context, arg db.GetBookmarkWithPageByUserIDAndURLsForUpdateParams) (db.GetBookmarkWithPageByUserIDAndURLsForUpdateRow, error) {
					lookedUp = arg.Urls
					for _, u := range arg.Urls {
						if u == "https://example.com/legacy/" {
							return db.GetBookmarkWithPageByUserIDAndURLsForUpdateRow{
								BookmarkID: uuid.New(),
								PageUrl:    u,
							}, nil
						}
					}
					return db.GetBookmarkWithPageByUserIDAndURLsForUpdateRow{}, pgx.ErrNoRows
				},
			}
			svc := NewBookmarkService(repo)
			res, err := svc.Import(context.Background(), uuid.New(), []byte(`<DL><DT><A HREF="https://example.com/legacy">Legacy</A></DL>`), ImportOptions{
				Format:      ImportFormatHTML,
				OnDuplicate: tc.strategy,
			})
			if err != nil {
				t.Fatalf("Import: %v", err)
			}
			if res.Skipped != tc.wantSkip || res.Merged != tc.wantMrg || res.Created != 0 || res.Failed != 0 {
				t.Errorf("result = %+v, want skipped=%d merged=%d", res, tc.wantSkip, tc.wantMrg)
			}
			if len(lookedUp) != 2 || lookedUp[0] != "https://example.com/legacy" || lookedUp[1] != "https://example.com/legacy/" {
				t.Errorf("lookedUp = %v, want [normalized, with slash]", lookedUp)
			}
		})
	}
}
