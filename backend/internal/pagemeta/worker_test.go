package pagemeta

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	db "github.com/travail/vellichor/backend/internal/db/sqlc"
)

type fakeWorkerQueries struct {
	mu           sync.Mutex
	claimed      []db.Page
	claimErr     error
	claimCalls   int
	succeeded    []db.UpdatePageMetaSucceededParams
	failed       []db.UpdatePageMetaFailedParams
	lastClaimArg db.ClaimPendingPagesParams
}

func (f *fakeWorkerQueries) ClaimPendingPages(_ context.Context, arg db.ClaimPendingPagesParams) ([]db.Page, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.claimCalls++
	f.lastClaimArg = arg
	if f.claimErr != nil {
		return nil, f.claimErr
	}
	limit := int(arg.RowLimit)
	if limit <= 0 || len(f.claimed) == 0 {
		return nil, nil
	}
	if limit > len(f.claimed) {
		limit = len(f.claimed)
	}
	out := slices.Clone(f.claimed[:limit])
	f.claimed = f.claimed[limit:]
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

func TestWorkerProcessOnceFailureClassification(t *testing.T) {
	tests := []struct {
		name          string
		rawURL        string
		fetchErr      error
		wantPermanent bool
	}{
		{"transient error", "https://example.com/fail", errors.New("unreachable"), false},
		{"permanent error", "https://example.com/404", ErrPermanent, true},
		{"invalid URL is permanent", "://bad-url", nil, true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			q := &fakeWorkerQueries{
				claimed: []db.Page{{ID: uuid.New(), Url: tc.rawURL, MetaStatus: "pending"}},
			}
			w := NewWorker(q, workerStubFetcher{err: tc.fetchErr})

			w.ProcessOnce(context.Background())

			if len(q.failed) != 1 {
				t.Fatalf("failed calls = %d, want 1", len(q.failed))
			}
			got := q.failed[0]
			if got.Permanent != tc.wantPermanent {
				t.Errorf("Permanent = %v, want %v", got.Permanent, tc.wantPermanent)
			}
			if got.MaxAttempts != DefaultMaxAttempts {
				t.Errorf("MaxAttempts = %d, want %d", got.MaxAttempts, DefaultMaxAttempts)
			}
			if !slices.Equal(got.BackoffSeconds, defaultRetryBackoffSeconds) {
				t.Errorf("BackoffSeconds = %v, want %v", got.BackoffSeconds, defaultRetryBackoffSeconds)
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

type funcFetcher func(context.Context, *url.URL) (Meta, error)

func (f funcFetcher) Fetch(ctx context.Context, u *url.URL) (Meta, error) {
	return f(ctx, u)
}

func TestWorkerRunContinuousNoHeadOfLineBlocking(t *testing.T) {
	slowStarted := make(chan struct{})
	releaseSlow := make(chan struct{})
	fastDone := make(chan struct{}, 2)

	q := &fakeWorkerQueries{
		claimed: []db.Page{
			{ID: uuid.New(), Url: "https://slow.example/1", MetaStatus: "pending"},
			{ID: uuid.New(), Url: "https://fast.example/1", MetaStatus: "pending"},
			{ID: uuid.New(), Url: "https://fast.example/2", MetaStatus: "pending"},
		},
	}

	fetcher := funcFetcher(func(ctx context.Context, u *url.URL) (Meta, error) {
		if u.Hostname() == "slow.example" {
			close(slowStarted)
			select {
			case <-releaseSlow:
				return Meta{Title: "slow"}, nil
			case <-ctx.Done():
				return Meta{}, ctx.Err()
			}
		}
		fastDone <- struct{}{}
		return Meta{Title: "fast"}, nil
	})

	w := NewWorker(q, fetcher, WithMaxConcurrent(2), WithPollInterval(time.Hour))
	ctx, cancel := context.WithCancel(context.Background())
	runDone := make(chan struct{})
	go func() {
		defer close(runDone)
		w.Run(ctx)
	}()

	select {
	case <-slowStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("slow fetch did not start")
	}

	// Both fast pages must complete while the slow fetch is still blocked.
	for i := range 2 {
		select {
		case <-fastDone:
		case <-time.After(2 * time.Second):
			t.Fatalf("fast fetch %d did not complete while slow fetch was blocked", i+1)
		}
	}

	close(releaseSlow)
	cancel()
	select {
	case <-runDone:
	case <-time.After(2 * time.Second):
		t.Fatal("worker.Run did not stop after cancel")
	}
}

func TestWorkerRunWaitsForInFlightOnCancel(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var finished atomic.Bool

	q := &fakeWorkerQueries{
		claimed: []db.Page{{ID: uuid.New(), Url: "https://example.com/inflight", MetaStatus: "pending"}},
	}
	fetcher := funcFetcher(func(_ context.Context, _ *url.URL) (Meta, error) {
		close(started)
		<-release
		finished.Store(true)
		return Meta{}, nil
	})

	w := NewWorker(q, fetcher, WithMaxConcurrent(1), WithPollInterval(time.Hour))
	ctx, cancel := context.WithCancel(context.Background())
	runDone := make(chan struct{})
	go func() {
		defer close(runDone)
		w.Run(ctx)
	}()

	<-started
	cancel()

	select {
	case <-runDone:
		t.Fatal("worker.Run returned before in-flight fetch finished")
	case <-time.After(50 * time.Millisecond):
	}

	close(release)
	select {
	case <-runDone:
	case <-time.After(2 * time.Second):
		t.Fatal("worker.Run did not return after in-flight fetch finished")
	}
	if !finished.Load() {
		t.Fatal("expected in-flight fetch to have finished")
	}
}

func TestWorkerRunStopsClaimingOnEmptyAndError(t *testing.T) {
	for _, tc := range []struct {
		name     string
		claimErr error
	}{
		{"empty queue", nil},
		{"claim error", errors.New("db down")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q := &fakeWorkerQueries{claimErr: tc.claimErr}
			w := NewWorker(q, workerStubFetcher{}, WithMaxConcurrent(2), WithPollInterval(time.Hour))

			ctx, cancel := context.WithCancel(context.Background())
			runDone := make(chan struct{})
			go func() {
				defer close(runDone)
				w.Run(ctx)
			}()

			time.Sleep(50 * time.Millisecond)
			cancel()
			<-runDone

			q.mu.Lock()
			calls := q.claimCalls
			q.mu.Unlock()
			if calls != 1 {
				t.Errorf("claimCalls = %d, want 1", calls)
			}
		})
	}
}

type statusWorkerQueries struct {
	fakeWorkerQueries
	succeedErr error
	failErr    error
	failStatus string
}

func (s *statusWorkerQueries) UpdatePageMetaSucceeded(_ context.Context, arg db.UpdatePageMetaSucceededParams) (db.Page, error) {
	if s.succeedErr != nil {
		return db.Page{}, s.succeedErr
	}
	return db.Page{ID: arg.ID, MetaStatus: "fetched"}, nil
}

func (s *statusWorkerQueries) UpdatePageMetaFailed(_ context.Context, arg db.UpdatePageMetaFailedParams) (db.Page, error) {
	if s.failErr != nil {
		return db.Page{}, s.failErr
	}
	return db.Page{ID: arg.ID, MetaStatus: s.failStatus}, nil
}

func TestWorkerOnFetchResult(t *testing.T) {
	t.Run("records succeeded and DB-derived failure outcomes", func(t *testing.T) {
		var mu sync.Mutex
		var got []string
		record := func(r string) {
			mu.Lock()
			got = append(got, r)
			mu.Unlock()
		}

		q := &statusWorkerQueries{
			fakeWorkerQueries: fakeWorkerQueries{
				claimed: []db.Page{{ID: uuid.New(), Url: "https://example.com/ok", MetaStatus: "pending"}},
			},
			failStatus: "failed",
		}
		w := NewWorker(q, funcFetcher(func(context.Context, *url.URL) (Meta, error) {
			return Meta{Title: "ok"}, nil
		}), WithOnFetchResult(record))
		w.ProcessOnce(context.Background())

		q.claimed = []db.Page{{ID: uuid.New(), Url: "https://example.com/fail", MetaStatus: "pending"}}
		w2 := NewWorker(q, funcFetcher(func(context.Context, *url.URL) (Meta, error) {
			return Meta{}, errors.New("temp error")
		}), WithOnFetchResult(record))
		w2.ProcessOnce(context.Background())

		q.failStatus = "pending"
		q.claimed = []db.Page{{ID: uuid.New(), Url: "https://example.com/retry", MetaStatus: "pending"}}
		w2.ProcessOnce(context.Background())

		want := []string{"succeeded", "failed_permanent", "failed_retryable"}
		if !slices.Equal(got, want) {
			t.Fatalf("results = %v, want %v", got, want)
		}
	})

	t.Run("does not record when DB update fails", func(t *testing.T) {
		var calls atomic.Int32
		record := func(string) { calls.Add(1) }

		q := &statusWorkerQueries{
			fakeWorkerQueries: fakeWorkerQueries{
				claimed: []db.Page{{ID: uuid.New(), Url: "https://example.com/ok", MetaStatus: "pending"}},
			},
			succeedErr: errors.New("db down"),
			failErr:    errors.New("db down"),
		}
		w := NewWorker(q, funcFetcher(func(context.Context, *url.URL) (Meta, error) {
			return Meta{Title: "ok"}, nil
		}), WithOnFetchResult(record))
		w.ProcessOnce(context.Background())

		q.claimed = []db.Page{{ID: uuid.New(), Url: "https://example.com/fail", MetaStatus: "pending"}}
		w2 := NewWorker(q, funcFetcher(func(context.Context, *url.URL) (Meta, error) {
			return Meta{}, errors.New("fetch err")
		}), WithOnFetchResult(record))
		w2.ProcessOnce(context.Background())

		if got := calls.Load(); got != 0 {
			t.Fatalf("onFetchResult called %d times on DB errors, want 0", got)
		}
	})
}
