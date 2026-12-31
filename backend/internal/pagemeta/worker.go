package pagemeta

import (
	"context"
	"errors"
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

// Retry backoff delays after failed attempts (1-indexed by the new attempt count).
var retryBackoff = map[int16]time.Duration{
	1: time.Minute,
	2: 10 * time.Minute,
}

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

// WithNow overrides the clock (useful in tests).
func WithNow(now func() time.Time) WorkerOption {
	return func(w *Worker) {
		if now != nil {
			w.now = now
		}
	}
}

// Worker fetches page metadata asynchronously for pages in 'pending' status.
type Worker struct {
	queries      WorkerQueries
	fetcher      Fetcher
	notifyCh     chan struct{}
	pollInterval time.Duration
	leaseSeconds int
	maxAttempts  int16
	now          func() time.Time
}

// NewWorker builds a Worker backed by queries and fetcher.
func NewWorker(queries WorkerQueries, fetcher Fetcher, opts ...WorkerOption) *Worker {
	w := &Worker{
		queries:      queries,
		fetcher:      fetcher,
		notifyCh:     make(chan struct{}, 1),
		pollInterval: DefaultPollInterval,
		leaseSeconds: DefaultLeaseSeconds,
		maxAttempts:  DefaultMaxAttempts,
		now:          time.Now,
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

// Run processes pending pages on startup, on notification, and on each tick
// until ctx is cancelled.
func (w *Worker) Run(ctx context.Context) {
	w.ProcessOnce(ctx)

	ticker := time.NewTicker(w.pollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-w.notifyCh:
			w.ProcessOnce(ctx)
		case <-ticker.C:
			w.ProcessOnce(ctx)
		}
	}
}

// ProcessOnce claims up to maxConcurrent pending pages and fetches them
// concurrently. It returns the number of claimed pages.
func (w *Worker) ProcessOnce(ctx context.Context) int {
	if w == nil || w.fetcher == nil || ctx.Err() != nil {
		return 0
	}

	pages, err := w.queries.ClaimPendingPages(ctx, db.ClaimPendingPagesParams{
		RowLimit:     maxConcurrent,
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
		w.recordFailure(ctx, page.ID, page.MetaAttempts, "", err)
		return
	}

	meta, err := w.fetcher.Fetch(ctx, pageURL)
	if err != nil {
		// During shutdown, do not consume a retry attempt; the lease will expire.
		if errors.Is(err, context.Canceled) || ctx.Err() != nil {
			return
		}
		w.recordFailure(ctx, page.ID, page.MetaAttempts, pageURL.Hostname(), err)
		return
	}

	if _, err := w.queries.UpdatePageMetaSucceeded(ctx, db.UpdatePageMetaSucceededParams{
		ID:          page.ID,
		Title:       textOrNull(meta.Title),
		Description: textOrNull(meta.Description),
		FaviconUrl:  textOrNull(meta.FaviconURL),
	}); err != nil && !errors.Is(err, context.Canceled) {
		slog.ErrorContext(ctx, "pagemeta: update page metadata succeeded failed",
			"page_id", page.ID,
			"error", err,
		)
	}
}

func (w *Worker) recordFailure(ctx context.Context, pageID uuid.UUID, currentAttempts int16, host string, fetchErr error) {
	// Log host only: query strings may contain secrets.
	slog.WarnContext(ctx, "pagemeta: fetch page metadata failed",
		"page_id", pageID,
		"host", host,
		"error", fetchErr,
	)

	nextAttempt := currentAttempts + 1
	var nextRetry pgtype.Timestamptz
	if nextAttempt < w.maxAttempts {
		delay, ok := retryBackoff[nextAttempt]
		if !ok {
			delay = 10 * time.Minute
		}
		nextRetry = pgtype.Timestamptz{Time: w.now().Add(delay), Valid: true}
	}

	if _, err := w.queries.UpdatePageMetaFailed(ctx, db.UpdatePageMetaFailedParams{
		ID:          pageID,
		MaxAttempts: w.maxAttempts,
		NextRetryAt: nextRetry,
	}); err != nil && !errors.Is(err, context.Canceled) {
		slog.ErrorContext(ctx, "pagemeta: update page metadata failed failed",
			"page_id", pageID,
			"error", err,
		)
	}
}

func textOrNull(s string) pgtype.Text {
	return pgtype.Text{String: s, Valid: s != ""}
}
