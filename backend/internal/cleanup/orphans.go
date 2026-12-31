package cleanup

import (
	"context"
	"errors"
	"log/slog"
	"time"
)

// orphanDeleter is the subset of db.Querier that RunOrphans needs.
type orphanDeleter interface {
	DeleteOrphanPages(ctx context.Context, graceSeconds float64) (int64, error)
	DeleteOrphanTags(ctx context.Context, graceSeconds float64) (int64, error)
}

// OrphanOption configures optional behavior of RunOrphans.
type OrphanOption func(*orphanConfig)

type orphanConfig struct {
	onDeleted func(target string, count int64)
}

// WithOnDeleted registers a callback invoked whenever orphan cleanup deletes
// one or more rows. Target is "orphan_pages" or "orphan_tags".
func WithOnDeleted(fn func(target string, count int64)) OrphanOption {
	return func(c *orphanConfig) {
		if fn != nil {
			c.onDeleted = fn
		}
	}
}

// RunOrphans deletes unreferenced pages and tags older than gracePeriod on a
// fixed interval until ctx is cancelled.
func RunOrphans(ctx context.Context, queries orphanDeleter, interval, gracePeriod time.Duration, opts ...OrphanOption) {
	var cfg orphanConfig
	for _, opt := range opts {
		opt(&cfg)
	}
	graceSeconds := gracePeriod.Seconds()
	deleteOrphans(ctx, queries, graceSeconds, cfg.onDeleted)

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			deleteOrphans(ctx, queries, graceSeconds, cfg.onDeleted)
		}
	}
}

func deleteOrphans(ctx context.Context, queries orphanDeleter, graceSeconds float64, onDeleted func(string, int64)) {
	if n, err := queries.DeleteOrphanPages(ctx, graceSeconds); err != nil {
		if !errors.Is(err, context.Canceled) {
			slog.ErrorContext(ctx, "cleanup: delete orphan pages failed", "error", err)
		}
	} else if n > 0 {
		slog.InfoContext(ctx, "cleanup: deleted orphan pages", "count", n)
		if onDeleted != nil {
			onDeleted("orphan_pages", n)
		}
	}

	if n, err := queries.DeleteOrphanTags(ctx, graceSeconds); err != nil {
		if !errors.Is(err, context.Canceled) {
			slog.ErrorContext(ctx, "cleanup: delete orphan tags failed", "error", err)
		}
	} else if n > 0 {
		slog.InfoContext(ctx, "cleanup: deleted orphan tags", "count", n)
		if onDeleted != nil {
			onDeleted("orphan_tags", n)
		}
	}
}
