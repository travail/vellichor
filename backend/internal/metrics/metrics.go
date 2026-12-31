// Package metrics exposes a minimal, dependency-free Prometheus text exposition
// endpoint (version 0.0.4) for database pool, pagemeta, rate limit, and cleanup
// telemetry.
package metrics

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	db "github.com/travail/vellichor/backend/internal/db/sqlc"
)

const (
	// contentType matches Prometheus text exposition format 0.0.4.
	contentType = "text/plain; version=0.0.4; charset=utf-8"

	// statusQueryTimeout bounds the CountPagesByMetaStatus query executed on scrape.
	statusQueryTimeout = time.Second
)

// PageStatusCounter is the subset of db.Querier used to count pages by meta_status.
type PageStatusCounter interface {
	CountPagesByMetaStatus(ctx context.Context) ([]db.CountPagesByMetaStatusRow, error)
}

// PoolStatProvider returns a snapshot of connection pool statistics.
type PoolStatProvider interface {
	Stat() *pgxpool.Stat
}

type rateLimitKey struct {
	method string
	path   string
}

// Registry holds all counters and scrape-time collectors for vellichor.
// All recording methods are safe for concurrent use.
type Registry struct {
	pool          PoolStatProvider
	statusCounter PageStatusCounter
	logger        *slog.Logger

	pageMetaSucceeded       atomic.Int64
	pageMetaFailedPermanent atomic.Int64
	pageMetaFailedRetryable atomic.Int64

	cleanupOrphanPages atomic.Int64
	cleanupOrphanTags  atomic.Int64

	mu                sync.Mutex
	rateLimitRejected map[rateLimitKey]*atomic.Int64
}

// NewRegistry returns a Registry wired to pool and statusCounter (either may be nil).
func NewRegistry(pool PoolStatProvider, statusCounter PageStatusCounter, logger *slog.Logger) *Registry {
	if logger == nil {
		logger = slog.Default()
	}
	return &Registry{
		pool:              pool,
		statusCounter:     statusCounter,
		logger:            logger,
		rateLimitRejected: make(map[rateLimitKey]*atomic.Int64),
	}
}

// RecordPageMetaFetch increments the fetch outcome counter.
// result should be one of "succeeded", "failed_permanent", or "failed_retryable".
func (r *Registry) RecordPageMetaFetch(result string) {
	if r == nil {
		return
	}
	switch result {
	case "succeeded":
		r.pageMetaSucceeded.Add(1)
	case "failed_permanent":
		r.pageMetaFailedPermanent.Add(1)
	case "failed_retryable":
		r.pageMetaFailedRetryable.Add(1)
	}
}

// RecordCleanupDeleted adds count to the cleanup deleted-row counter for target
// ("orphan_pages" or "orphan_tags").
func (r *Registry) RecordCleanupDeleted(target string, count int64) {
	if r == nil || count <= 0 {
		return
	}
	switch target {
	case "orphan_pages":
		r.cleanupOrphanPages.Add(count)
	case "orphan_tags":
		r.cleanupOrphanTags.Add(count)
	}
}

// RecordRateLimitRejected increments the rejection counter for a static rule
// method and path pair.
func (r *Registry) RecordRateLimitRejected(method, path string) {
	if r == nil {
		return
	}
	key := rateLimitKey{method: method, path: path}
	r.mu.Lock()
	c, ok := r.rateLimitRejected[key]
	if !ok {
		c = &atomic.Int64{}
		r.rateLimitRejected[key] = c
	}
	r.mu.Unlock()
	c.Add(1)
}

// Handler returns an http.Handler that serves GET /metrics in Prometheus text format.
func (r *Registry) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /metrics", func(w http.ResponseWriter, req *http.Request) {
		body := r.Render(req.Context())
		w.Header().Set("Content-Type", contentType)
		w.WriteHeader(http.StatusOK)
		if _, err := w.Write([]byte(body)); err != nil {
			r.logger.ErrorContext(req.Context(), "metrics: write response failed", "error", err)
		}
	})
	return mux
}

// Render collects current metrics and renders them in Prometheus text format.
func (r *Registry) Render(ctx context.Context) string {
	var b strings.Builder

	if r.pool != nil {
		if st := r.pool.Stat(); st != nil {
			writeGauge(&b, "vellichor_db_pool_total_conns", "Total number of connections in the pool.", float64(st.TotalConns()))
			writeGauge(&b, "vellichor_db_pool_acquired_conns", "Number of currently acquired connections in the pool.", float64(st.AcquiredConns()))
			writeGauge(&b, "vellichor_db_pool_idle_conns", "Number of currently idle connections in the pool.", float64(st.IdleConns()))
			writeGauge(&b, "vellichor_db_pool_constructing_conns", "Number of connections with construction in progress.", float64(st.ConstructingConns()))
			writeGauge(&b, "vellichor_db_pool_max_conns", "Maximum size of the pool.", float64(st.MaxConns()))
			writeCounter(&b, "vellichor_db_pool_acquire_count_total", "Cumulative count of successful acquires from the pool.", float64(st.AcquireCount()))
			writeCounter(&b, "vellichor_db_pool_acquire_duration_seconds_total", "Total duration of all successful acquires from the pool in seconds.", st.AcquireDuration().Seconds())
		}
	}

	if r.statusCounter != nil {
		qctx, cancel := context.WithTimeout(ctx, statusQueryTimeout)
		rows, err := r.statusCounter.CountPagesByMetaStatus(qctx)
		cancel()
		if err != nil {
			// Omit the metric family on error so failures do not masquerade as zero counts.
			r.logger.ErrorContext(ctx, "metrics: count pages by meta_status failed", "error", err)
		} else {
			counts := map[string]int64{
				"pending": 0,
				"fetched": 0,
				"failed":  0,
			}
			for _, row := range rows {
				counts[row.MetaStatus] = row.Count
			}
			statuses := make([]string, 0, len(counts))
			for s := range counts {
				statuses = append(statuses, s)
			}
			sort.Strings(statuses)
			b.WriteString("# HELP vellichor_pagemeta_pages Number of pages grouped by metadata fetch status.\n")
			b.WriteString("# TYPE vellichor_pagemeta_pages gauge\n")
			for _, s := range statuses {
				fmt.Fprintf(&b, "vellichor_pagemeta_pages{status=\"%s\"} %d\n", escapeLabel(s), counts[s])
			}
		}
	}

	b.WriteString("# HELP vellichor_pagemeta_fetch_total Cumulative count of page metadata fetch outcomes.\n")
	b.WriteString("# TYPE vellichor_pagemeta_fetch_total counter\n")
	fmt.Fprintf(&b, "vellichor_pagemeta_fetch_total{result=\"failed_permanent\"} %d\n", r.pageMetaFailedPermanent.Load())
	fmt.Fprintf(&b, "vellichor_pagemeta_fetch_total{result=\"failed_retryable\"} %d\n", r.pageMetaFailedRetryable.Load())
	fmt.Fprintf(&b, "vellichor_pagemeta_fetch_total{result=\"succeeded\"} %d\n", r.pageMetaSucceeded.Load())

	b.WriteString("# HELP vellichor_cleanup_deleted_rows_total Cumulative count of rows deleted by background orphan cleanup.\n")
	b.WriteString("# TYPE vellichor_cleanup_deleted_rows_total counter\n")
	fmt.Fprintf(&b, "vellichor_cleanup_deleted_rows_total{target=\"orphan_pages\"} %d\n", r.cleanupOrphanPages.Load())
	fmt.Fprintf(&b, "vellichor_cleanup_deleted_rows_total{target=\"orphan_tags\"} %d\n", r.cleanupOrphanTags.Load())

	r.mu.Lock()
	keys := make([]rateLimitKey, 0, len(r.rateLimitRejected))
	vals := make(map[rateLimitKey]int64, len(r.rateLimitRejected))
	for k, c := range r.rateLimitRejected {
		keys = append(keys, k)
		vals[k] = c.Load()
	}
	r.mu.Unlock()
	if len(keys) > 0 {
		sort.Slice(keys, func(i, j int) bool {
			if keys[i].method != keys[j].method {
				return keys[i].method < keys[j].method
			}
			return keys[i].path < keys[j].path
		})
		b.WriteString("# HELP vellichor_ratelimit_rejected_total Cumulative count of requests rejected by rate limiting.\n")
		b.WriteString("# TYPE vellichor_ratelimit_rejected_total counter\n")
		for _, k := range keys {
			fmt.Fprintf(&b, "vellichor_ratelimit_rejected_total{method=\"%s\",path=\"%s\"} %d\n",
				escapeLabel(k.method), escapeLabel(k.path), vals[k])
		}
	}

	return b.String()
}

func writeGauge(b *strings.Builder, name, help string, val float64) {
	fmt.Fprintf(b, "# HELP %s %s\n# TYPE %s gauge\n%s %s\n", name, help, name, name, formatFloat(val))
}

func writeCounter(b *strings.Builder, name, help string, val float64) {
	fmt.Fprintf(b, "# HELP %s %s\n# TYPE %s counter\n%s %s\n", name, help, name, name, formatFloat(val))
}

func formatFloat(v float64) string {
	return strconv.FormatFloat(v, 'g', -1, 64)
}

func escapeLabel(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, "\n", `\n`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	return s
}
