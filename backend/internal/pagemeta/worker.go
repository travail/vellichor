package pagemeta

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	db "github.com/travail/vellichor/backend/internal/db/sqlc"
)

const (
	// DefaultPollInterval is how often the worker checks for pending pages
	// when no notification arrives.
	DefaultPollInterval = 30 * time.Second
	// DefaultLeaseSeconds is how long a claimed page stays leased before
	// another worker cycle may reclaim it after a crash.
	DefaultLeaseSeconds = 60
	// DefaultMaxAttempts is how many failed attempts are allowed before a page
	// transitions to 'failed'.
	DefaultMaxAttempts = 3
)

// defaultRetryBackoffSeconds lists the retry backoff delays in seconds
// (1-indexed by the new attempt count; attempts past the end fall back to the
// last element).
var defaultRetryBackoffSeconds = []float64{60, 600}

// WorkerQueries is the subset of db.Querier required by Worker.
type WorkerQueries interface {
	ClaimPendingPages(ctx context.Context, arg db.ClaimPendingPagesParams) ([]db.Page, error)
	UpdatePageMetaSucceeded(ctx context.Context, arg db.UpdatePageMetaSucceededParams) (db.Page, error)
	UpdatePageMetaFailed(ctx context.Context, arg db.UpdatePageMetaFailedParams) (db.Page, error)
}

// WorkerOption configures optional behavior of Worker.
type WorkerOption func(*Worker)

// WithPollInterval sets the periodic polling interval.
func WithPollInterval(d time.Duration) WorkerOption {
	return func(w *Worker) {
		if d > 0 {
			w.pollInterval = d
		}
	}
}

// WithLeaseSeconds sets the lease duration used when claiming pending pages.
func WithLeaseSeconds(secs int) WorkerOption {
	return func(w *Worker) {
		if secs > 0 {
			w.leaseSeconds = secs
		}
	}
}

// WithMaxAttempts sets the maximum number of failed fetch attempts before a
// page transitions to 'failed'.
func WithMaxAttempts(n int16) WorkerOption {
	return func(w *Worker) {
		if n > 0 {
			w.maxAttempts = n
		}
	}
}

// WithMaxConcurrent sets the maximum number of fetches the worker runs in
// parallel. When paired with HTTPFetcher, n must not exceed maxConcurrent (8)
// because excess concurrent fetches fail immediately with errBusy and consume
// retry attempts.
func WithMaxConcurrent(n int) WorkerOption {
	return func(w *Worker) {
		if n > 0 {
			w.maxConcurrent = n
		}
	}
}

// WithOnFetchResult registers a thread-safe callback invoked after a fetch
// outcome has been persisted to the database. result is one of "succeeded",
// "failed_permanent", or "failed_retryable".
func WithOnFetchResult(fn func(result string)) WorkerOption {
	return func(w *Worker) {
		if fn != nil {
			w.onFetchResult = fn
		}
	}
}

// Worker fetches page metadata asynchronously for pages in 'pending' status.
type Worker struct {
	queries       WorkerQueries
	fetcher       Fetcher
	notifyCh      chan struct{}
	pollInterval  time.Duration
	leaseSeconds  int
	maxAttempts   int16
	maxConcurrent int
	onFetchResult func(result string)
}

// NewWorker builds a Worker backed by queries and fetcher.
func NewWorker(queries WorkerQueries, fetcher Fetcher, opts ...WorkerOption) *Worker {
	w := &Worker{
		queries:       queries,
		fetcher:       fetcher,
		notifyCh:      make(chan struct{}, 1),
		pollInterval:  DefaultPollInterval,
		leaseSeconds:  DefaultLeaseSeconds,
		maxAttempts:   DefaultMaxAttempts,
		maxConcurrent: maxConcurrent,
	}
	for _, opt := range opts {
		opt(w)
	}
	return w
}

// Notify wakes the worker without blocking.
func (w *Worker) Notify() {
	if w == nil {
		return
	}
	select {
	case w.notifyCh <- struct{}{}:
	default:
	}
}

// Run continuously claims pending pages up to the number of free concurrency
// slots on startup, on notification, on each tick, and whenever a fetch
// completes while more pages may remain queued. It stops claiming when ctx is
// cancelled and waits for in-flight fetches to finish before returning.
func (w *Worker) Run(ctx context.Context) {
	if w == nil || w.fetcher == nil {
		return
	}

	ticker := time.NewTicker(w.pollInterval)
	defer ticker.Stop()

	doneCh := make(chan struct{}, w.maxConcurrent)
	var wg sync.WaitGroup
	inFlight := 0
	queueMayHaveMore := true

	for ctx.Err() == nil {
		if queueMayHaveMore && inFlight < w.maxConcurrent {
			available := w.maxConcurrent - inFlight
			pages, err := w.queries.ClaimPendingPages(ctx, db.ClaimPendingPagesParams{
				RowLimit:     int32(available),
				LeaseSeconds: float64(w.leaseSeconds),
			})
			if err != nil {
				if !errors.Is(err, context.Canceled) {
					slog.ErrorContext(ctx, "pagemeta: claim pending pages failed", "error", err)
				}
				queueMayHaveMore = false
			} else {
				for _, page := range pages {
					inFlight++
					wg.Add(1)
					go func(p db.Page) {
						defer func() {
							doneCh <- struct{}{}
							wg.Done()
						}()
						w.fetchOne(ctx, p)
					}(page)
				}
				if len(pages) < available {
					queueMayHaveMore = false
				}
			}
		}

		select {
		case <-ctx.Done():
			wg.Wait()
			return
		case <-doneCh:
			inFlight--
		case <-w.notifyCh:
			queueMayHaveMore = true
		case <-ticker.C:
			queueMayHaveMore = true
		}
	}

	wg.Wait()
}

// ProcessOnce claims up to maxConcurrent pending pages and fetches them
// concurrently. It returns the number of claimed pages.
func (w *Worker) ProcessOnce(ctx context.Context) int {
	if w == nil || w.fetcher == nil || ctx.Err() != nil {
		return 0
	}

	pages, err := w.queries.ClaimPendingPages(ctx, db.ClaimPendingPagesParams{
		RowLimit:     int32(w.maxConcurrent),
		LeaseSeconds: float64(w.leaseSeconds),
	})
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			slog.ErrorContext(ctx, "pagemeta: claim pending pages failed", "error", err)
		}
		return 0
	}
	if len(pages) == 0 {
		return 0
	}

	var wg sync.WaitGroup
	for _, page := range pages {
		wg.Add(1)
		go func(p db.Page) {
			defer wg.Done()
			w.fetchOne(ctx, p)
		}(page)
	}
	wg.Wait()
	return len(pages)
}

func (w *Worker) fetchOne(ctx context.Context, page db.Page) {
	pageURL, err := url.Parse(page.Url)
	if err != nil {
		w.recordFailure(ctx, page.ID, "", fmt.Errorf("%w: invalid url", ErrPermanent))
		return
	}

	meta, err := w.fetcher.Fetch(ctx, pageURL)
	if err != nil {
		// During shutdown, do not consume a retry attempt; the lease will expire.
		if errors.Is(err, context.Canceled) || ctx.Err() != nil {
			return
		}
		w.recordFailure(ctx, page.ID, pageURL.Hostname(), err)
		return
	}

	if _, err := w.queries.UpdatePageMetaSucceeded(ctx, db.UpdatePageMetaSucceededParams{
		ID:          page.ID,
		Title:       textOrNull(meta.Title),
		Description: textOrNull(meta.Description),
		FaviconUrl:  textOrNull(meta.FaviconURL),
	}); err != nil {
		if !errors.Is(err, context.Canceled) {
			slog.ErrorContext(ctx, "pagemeta: update page metadata succeeded failed",
				"page_id", page.ID,
				"error", err,
			)
		}
		return
	}
	if w.onFetchResult != nil {
		w.onFetchResult("succeeded")
	}
}

func (w *Worker) recordFailure(ctx context.Context, pageID uuid.UUID, host string, fetchErr error) {
	permanent := errors.Is(fetchErr, ErrPermanent)
	// Log host only: query strings may contain secrets.
	slog.WarnContext(ctx, "pagemeta: fetch page metadata failed",
		"page_id", pageID,
		"host", host,
		"permanent", permanent,
		"error", fetchErr,
	)

	updated, err := w.queries.UpdatePageMetaFailed(ctx, db.UpdatePageMetaFailedParams{
		ID:             pageID,
		Permanent:      permanent,
		MaxAttempts:    w.maxAttempts,
		BackoffSeconds: defaultRetryBackoffSeconds,
	})
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			slog.ErrorContext(ctx, "pagemeta: record failed attempt failed",
				"page_id", pageID,
				"error", err,
			)
		}
		return
	}
	if w.onFetchResult != nil {
		if updated.MetaStatus == "failed" {
			w.onFetchResult("failed_permanent")
		} else {
			w.onFetchResult("failed_retryable")
		}
	}
}

func textOrNull(s string) pgtype.Text {
	return pgtype.Text{String: s, Valid: s != ""}
}
