package pagemeta

import (
	"context"
	"errors"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	db "github.com/travail/vellichor/backend/internal/db/sqlc"
)

type fakeWorkerQueries struct {
	mu           sync.Mutex
	claimed      []db.Page
	claimErr     error
	succeeded    []db.UpdatePageMetaSucceededParams
	failed       []db.UpdatePageMetaFailedParams
	lastClaimArg db.ClaimPendingPagesParams
}

func (f *fakeWorkerQueries) ClaimPendingPages(_ context.Context, arg db.ClaimPendingPagesParams) ([]db.Page, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastClaimArg = arg
	if f.claimErr != nil {
		return nil, f.claimErr
	}
	out := f.claimed
	f.claimed = nil
	return out, nil
}

func (f *fakeWorkerQueries) UpdatePageMetaSucceeded(_ context.Context, arg db.UpdatePageMetaSucceededParams) (db.Page, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.succeeded = append(f.succeeded, arg)
	return db.Page{ID: arg.ID, MetaStatus: "fetched"}, nil
}

func (f *fakeWorkerQueries) UpdatePageMetaFailed(_ context.Context, arg db.UpdatePageMetaFailedParams) (db.Page, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failed = append(f.failed, arg)
	return db.Page{ID: arg.ID}, nil
}

type workerStubFetcher struct {
	meta Meta
	err  error
}

func (s workerStubFetcher) Fetch(_ context.Context, _ *url.URL) (Meta, error) {
	return s.meta, s.err
}

func TestWorkerProcessOnceSuccess(t *testing.T) {
	pageID := uuid.New()
	q := &fakeWorkerQueries{
		claimed: []db.Page{{ID: pageID, Url: "https://example.com/a", MetaStatus: "pending"}},
	}
	w := NewWorker(q, workerStubFetcher{
		meta: Meta{Title: "Example", Description: "Desc", FaviconURL: "https://example.com/fav.ico"},
	})

	if got := w.ProcessOnce(context.Background()); got != 1 {
		t.Fatalf("ProcessOnce = %d, want 1", got)
	}
	if q.lastClaimArg.RowLimit != maxConcurrent {
		t.Errorf("RowLimit = %d, want %d", q.lastClaimArg.RowLimit, maxConcurrent)
	}
	if q.lastClaimArg.LeaseSeconds != DefaultLeaseSeconds {
		t.Errorf("LeaseSeconds = %v, want %d", q.lastClaimArg.LeaseSeconds, DefaultLeaseSeconds)
	}
	if len(q.succeeded) != 1 {
		t.Fatalf("succeeded calls = %d, want 1", len(q.succeeded))
	}
	if got := q.succeeded[0]; got.Title.String != "Example" || got.Description.String != "Desc" || got.FaviconUrl.String != "https://example.com/fav.ico" {
		t.Errorf("unexpected succeeded params: %+v", got)
	}
	if len(q.failed) != 0 {
		t.Errorf("failed calls = %d, want 0", len(q.failed))
	}
}

func TestWorkerProcessOnceBackoffAndFinalFailure(t *testing.T) {
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)

	tests := []struct {
		name         string
		attempts     int16
		wantHasRetry bool
		wantDelay    time.Duration
	}{
		{"first failure backs off 1m", 0, true, time.Minute},
		{"second failure backs off 10m", 1, true, 10 * time.Minute},
		{"third failure marks failed without retry", 2, false, 0},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			q := &fakeWorkerQueries{
				claimed: []db.Page{{ID: uuid.New(), Url: "https://example.com/fail", MetaStatus: "pending", MetaAttempts: tc.attempts}},
			}
			w := NewWorker(q, workerStubFetcher{err: errors.New("unreachable")}, WithNow(func() time.Time { return now }))

			w.ProcessOnce(context.Background())

			if len(q.failed) != 1 {
				t.Fatalf("failed calls = %d, want 1", len(q.failed))
			}
			got := q.failed[0]
			if got.MaxAttempts != DefaultMaxAttempts {
				t.Errorf("MaxAttempts = %d, want %d", got.MaxAttempts, DefaultMaxAttempts)
			}
			if got.NextRetryAt.Valid != tc.wantHasRetry {
				t.Fatalf("NextRetryAt.Valid = %v, want %v", got.NextRetryAt.Valid, tc.wantHasRetry)
			}
			if tc.wantHasRetry && !got.NextRetryAt.Time.Equal(now.Add(tc.wantDelay)) {
				t.Errorf("NextRetryAt = %v, want %v", got.NextRetryAt.Time, now.Add(tc.wantDelay))
			}
		})
	}
}

func TestWorkerProcessOnceCanceledSkipsAttempt(t *testing.T) {
	q := &fakeWorkerQueries{
		claimed: []db.Page{{ID: uuid.New(), Url: "https://example.com/cancel", MetaStatus: "pending"}},
	}
	w := NewWorker(q, workerStubFetcher{err: context.Canceled})

	w.ProcessOnce(context.Background())

	if len(q.failed) != 0 {
		t.Errorf("expected no failed update on context.Canceled, got %d", len(q.failed))
	}
	if len(q.succeeded) != 0 {
		t.Errorf("expected no succeeded update on context.Canceled, got %d", len(q.succeeded))
	}
}
