package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	db "github.com/travail/vellichor/backend/internal/db/sqlc"
)

func makeExportFirstRow(i int, id uuid.UUID, t time.Time) db.ListFirstBookmarksForExportByUserIDRow {
	return db.ListFirstBookmarksForExportByUserIDRow{
		BookmarkID:        id,
		BookmarkCreatedAt: pgtype.Timestamptz{Time: t, Valid: true},
		BookmarkUpdatedAt: pgtype.Timestamptz{Time: t, Valid: true},
		PageUrl:           fmt.Sprintf("https://example.com/%d", i),
		PageTitle:         pgtype.Text{String: fmt.Sprintf("Title %d", i), Valid: true},
	}
}

func makeExportNextRow(i int, id uuid.UUID, t time.Time) db.ListNextBookmarksForExportByUserIDRow {
	return db.ListNextBookmarksForExportByUserIDRow{
		BookmarkID:        id,
		BookmarkCreatedAt: pgtype.Timestamptz{Time: t, Valid: true},
		BookmarkUpdatedAt: pgtype.Timestamptz{Time: t, Valid: true},
		PageUrl:           fmt.Sprintf("https://example.com/%d", i),
		PageTitle:         pgtype.Text{String: fmt.Sprintf("Title %d", i), Valid: true},
	}
}

func TestBookmarkServiceExportMultiPage(t *testing.T) {
	userID := uuid.New()
	base := time.Unix(1700000000, 0)
	ids := make([]uuid.UUID, 5)
	for i := range ids {
		ids[i] = uuid.New()
	}

	nextCalls := 0
	repo := &fakeBookmarkRepo{
		listFirstExportFn: func(ctx context.Context, arg db.ListFirstBookmarksForExportByUserIDParams) ([]db.ListFirstBookmarksForExportByUserIDRow, error) {
			if arg.UserID != userID || arg.PageSize != 2 {
				t.Fatalf("unexpected first page args: %+v", arg)
			}
			return []db.ListFirstBookmarksForExportByUserIDRow{
				makeExportFirstRow(1, ids[0], base),
				makeExportFirstRow(2, ids[1], base.Add(time.Second)),
			}, nil
		},
		listNextExportFn: func(ctx context.Context, arg db.ListNextBookmarksForExportByUserIDParams) ([]db.ListNextBookmarksForExportByUserIDRow, error) {
			nextCalls++
			switch nextCalls {
			case 1:
				if arg.AfterID != ids[1] {
					t.Errorf("page 2 cursor id = %v, want %v", arg.AfterID, ids[1])
				}
				return []db.ListNextBookmarksForExportByUserIDRow{
					makeExportNextRow(3, ids[2], base.Add(2*time.Second)),
					makeExportNextRow(4, ids[3], base.Add(3*time.Second)),
				}, nil
			case 2:
				if arg.AfterID != ids[3] {
					t.Errorf("page 3 cursor id = %v, want %v", arg.AfterID, ids[3])
				}
				return []db.ListNextBookmarksForExportByUserIDRow{
					makeExportNextRow(5, ids[4], base.Add(4*time.Second)),
				}, nil
			default:
				t.Fatalf("unexpected extra ListNextBookmarksForExportByUserID call #%d", nextCalls)
				return nil, nil
			}
		},
		getTagsByBookmarkIDsFn: func(ctx context.Context, reqIDs []uuid.UUID) ([]db.GetTagsByBookmarkIDsRow, error) {
			var out []db.GetTagsByBookmarkIDsRow
			for _, id := range reqIDs {
				if id == ids[0] {
					out = append(out, db.GetTagsByBookmarkIDsRow{BookmarkID: id, Name: "first-tag"})
				}
				if id == ids[4] {
					out = append(out, db.GetTagsByBookmarkIDsRow{BookmarkID: id, Name: "last-tag"})
				}
			}
			return out, nil
		},
	}

	svc := NewBookmarkService(repo)
	rc, err := svc.exportWithPageSize(context.Background(), userID, 2)
	if err != nil {
		t.Fatalf("exportWithPageSize: %v", err)
	}
	defer func() { _ = rc.Close() }()

	body, err := io.ReadAll(rc)
	if err != nil {
		t.Fatalf("ReadAll: %v", err)
	}
	html := string(body)

	// len(page 3) == 1 < pageSize (2), so no 3rd next-page query must be issued.
	if nextCalls != 2 {
		t.Errorf("nextCalls = %d, want 2", nextCalls)
	}
	prev := -1
	for i := 1; i <= 5; i++ {
		needle := fmt.Sprintf("https://example.com/%d", i)
		pos := strings.Index(html, needle)
		if pos <= prev {
			t.Errorf("entry %d (%q) missing or out of order (pos=%d, prev=%d)", i, needle, pos, prev)
		}
		prev = pos
	}
	if !strings.Contains(html, `TAGS="first-tag"`) || !strings.Contains(html, `TAGS="last-tag"`) {
		t.Errorf("missing expected tags in output:\n%s", html)
	}
}

func TestBookmarkServiceExportErrors(t *testing.T) {
	dbErr := errors.New("boom")

	t.Run("first page DB error returns from Export before streaming", func(t *testing.T) {
		repo := &fakeBookmarkRepo{
			listFirstExportFn: func(ctx context.Context, arg db.ListFirstBookmarksForExportByUserIDParams) ([]db.ListFirstBookmarksForExportByUserIDRow, error) {
				return nil, dbErr
			},
		}
		svc := NewBookmarkService(repo)
		rc, err := svc.exportWithPageSize(context.Background(), uuid.New(), 2)
		if !errors.Is(err, dbErr) {
			t.Fatalf("err = %v, want %v", err, dbErr)
		}
		if rc != nil {
			_ = rc.Close()
			t.Errorf("expected nil reader on first-page error")
		}
	})

	t.Run("first page tags error returns from Export before streaming", func(t *testing.T) {
		repo := &fakeBookmarkRepo{
			listFirstExportFn: func(ctx context.Context, arg db.ListFirstBookmarksForExportByUserIDParams) ([]db.ListFirstBookmarksForExportByUserIDRow, error) {
				return []db.ListFirstBookmarksForExportByUserIDRow{
					makeExportFirstRow(1, uuid.New(), time.Unix(1700000000, 0)),
				}, nil
			},
			getTagsByBookmarkIDsFn: func(ctx context.Context, ids []uuid.UUID) ([]db.GetTagsByBookmarkIDsRow, error) {
				return nil, dbErr
			},
		}
		svc := NewBookmarkService(repo)
		rc, err := svc.exportWithPageSize(context.Background(), uuid.New(), 2)
		if !errors.Is(err, dbErr) {
			t.Fatalf("err = %v, want %v", err, dbErr)
		}
		if rc != nil {
			_ = rc.Close()
			t.Errorf("expected nil reader on first-page tag error")
		}
	})

	t.Run("second page DB error propagates via pipe reader", func(t *testing.T) {
		repo := &fakeBookmarkRepo{
			listFirstExportFn: func(ctx context.Context, arg db.ListFirstBookmarksForExportByUserIDParams) ([]db.ListFirstBookmarksForExportByUserIDRow, error) {
				return []db.ListFirstBookmarksForExportByUserIDRow{
					makeExportFirstRow(1, uuid.New(), time.Unix(1700000000, 0)),
				}, nil
			},
			listNextExportFn: func(ctx context.Context, arg db.ListNextBookmarksForExportByUserIDParams) ([]db.ListNextBookmarksForExportByUserIDRow, error) {
				return nil, dbErr
			},
		}
		svc := NewBookmarkService(repo)
		rc, err := svc.exportWithPageSize(context.Background(), uuid.New(), 1)
		if err != nil {
			t.Fatalf("exportWithPageSize: %v", err)
		}
		defer func() { _ = rc.Close() }()

		_, err = io.ReadAll(rc)
		if !errors.Is(err, dbErr) {
			t.Fatalf("ReadAll err = %v, want %v", err, dbErr)
		}
	})

	t.Run("second page tags error propagates via pipe reader", func(t *testing.T) {
		tagCall := 0
		repo := &fakeBookmarkRepo{
			listFirstExportFn: func(ctx context.Context, arg db.ListFirstBookmarksForExportByUserIDParams) ([]db.ListFirstBookmarksForExportByUserIDRow, error) {
				return []db.ListFirstBookmarksForExportByUserIDRow{
					makeExportFirstRow(1, uuid.New(), time.Unix(1700000000, 0)),
				}, nil
			},
			listNextExportFn: func(ctx context.Context, arg db.ListNextBookmarksForExportByUserIDParams) ([]db.ListNextBookmarksForExportByUserIDRow, error) {
				return []db.ListNextBookmarksForExportByUserIDRow{
					makeExportNextRow(2, uuid.New(), time.Unix(1700000001, 0)),
				}, nil
			},
			getTagsByBookmarkIDsFn: func(ctx context.Context, ids []uuid.UUID) ([]db.GetTagsByBookmarkIDsRow, error) {
				tagCall++
				if tagCall == 2 {
					return nil, dbErr
				}
				return nil, nil
			},
		}
		svc := NewBookmarkService(repo)
		rc, err := svc.exportWithPageSize(context.Background(), uuid.New(), 1)
		if err != nil {
			t.Fatalf("exportWithPageSize: %v", err)
		}
		defer func() { _ = rc.Close() }()

		_, err = io.ReadAll(rc)
		if !errors.Is(err, dbErr) {
			t.Fatalf("ReadAll err = %v, want %v", err, dbErr)
		}
	})
}

func TestBookmarkServiceExportEarlyCloseStopsWriter(t *testing.T) {
	done := make(chan struct{})
	repo := &fakeBookmarkRepo{
		listFirstExportFn: func(ctx context.Context, arg db.ListFirstBookmarksForExportByUserIDParams) ([]db.ListFirstBookmarksForExportByUserIDRow, error) {
			return []db.ListFirstBookmarksForExportByUserIDRow{
				makeExportFirstRow(1, uuid.New(), time.Unix(1700000000, 0)),
			}, nil
		},
	}

	svc := NewBookmarkService(repo)
	pr, pw := io.Pipe()
	firstRows := firstExportRows([]db.ListFirstBookmarksForExportByUserIDRow{
		makeExportFirstRow(1, uuid.New(), time.Unix(1700000000, 0)),
	})
	go func() {
		defer close(done)
		err := svc.writeExportPages(context.Background(), pw, uuid.New(), 2, firstRows, nil)
		_ = pw.CloseWithError(err)
	}()

	if err := pr.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("writer goroutine did not exit after reader Close")
	}
}

func TestBookmarkServiceExportJSONAndCSV(t *testing.T) {
	id := uuid.New()
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	repo := &fakeBookmarkRepo{
		listFirstExportFn: func(ctx context.Context, arg db.ListFirstBookmarksForExportByUserIDParams) ([]db.ListFirstBookmarksForExportByUserIDRow, error) {
			return []db.ListFirstBookmarksForExportByUserIDRow{
				{
					BookmarkID:         id,
					Rate:               pgtype.Int2{Int16: 5, Valid: true},
					Note:               pgtype.Text{String: "memo", Valid: true},
					CustomTitle:        pgtype.Text{String: "custom", Valid: true},
					CustomDescription:  pgtype.Text{String: "cdesc", Valid: true},
					IsPublic:           true,
					BookmarkCreatedAt:  pgtype.Timestamptz{Time: now, Valid: true},
					BookmarkUpdatedAt:  pgtype.Timestamptz{Time: now, Valid: true},
					PageUrl:            "https://example.com/1",
					RawPageTitle:       pgtype.Text{String: "raw title", Valid: true},
					RawPageDescription: pgtype.Text{String: "raw desc", Valid: true},
				},
			}, nil
		},
		getTagsByBookmarkIDsFn: func(ctx context.Context, ids []uuid.UUID) ([]db.GetTagsByBookmarkIDsRow, error) {
			return []db.GetTagsByBookmarkIDsRow{
				{BookmarkID: id, Name: "a,b"},
				{BookmarkID: id, Name: "a b"},
				{BookmarkID: id, Name: "go"},
			}, nil
		},
	}

	svc := NewBookmarkService(repo)
	doc, err := svc.ExportJSON(context.Background(), uuid.New())
	if err != nil {
		t.Fatalf("ExportJSON: %v", err)
	}
	if doc.Version != 1 || len(doc.Bookmarks) != 1 {
		t.Fatalf("unexpected doc: %+v", doc)
	}
	b := doc.Bookmarks[0]
	if b.Title == nil || *b.Title != "raw title" || b.CustomTitle == nil || *b.CustomTitle != "custom" || b.Note == nil || *b.Note != "memo" || b.Rate == nil || *b.Rate != 5 || !b.IsPublic {
		t.Errorf("unexpected JSON bookmark: %+v", b)
	}

	rc, err := svc.ExportStream(context.Background(), uuid.New(), ExportFormatCSV)
	if err != nil {
		t.Fatalf("ExportStream CSV: %v", err)
	}
	defer func() { _ = rc.Close() }()
	raw, err := io.ReadAll(rc)
	if err != nil {
		t.Fatalf("ReadAll CSV: %v", err)
	}
	csvText := string(raw)
	if !strings.Contains(csvText, "https://example.com/1,raw title,raw desc,custom,cdesc,memo,5,true,\"a b,go\",") {
		t.Errorf("unexpected CSV output:\n%s", csvText)
	}
}
