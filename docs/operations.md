# Operations Runbook

This document covers safe database migrations, backup and restore procedures,
database connection pool tuning, and the optional Prometheus `/metrics`
endpoint for the vellichor backend.

## Database Migrations

Migrations are managed with [goose](https://github.com/pressly/goose) and
embedded into the server binary (`backend/migrations/`).

### Safety Conventions for Online Indexes

goose wraps each migration in a transaction by default, which prevents
`CREATE INDEX CONCURRENTLY` and `DROP INDEX CONCURRENTLY`. For index additions
or removals on existing tables with traffic:

1. Put `-- +goose NO TRANSACTION` above `-- +goose Up`.
2. Set a bounded `lock_timeout` before DDL and reset it afterward:

```sql
-- +goose NO TRANSACTION
-- +goose Up
SET lock_timeout = '5s';
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_example ON table_name (col);
RESET lock_timeout;

-- +goose Down
SET lock_timeout = '5s';
DROP INDEX CONCURRENTLY IF EXISTS idx_example;
RESET lock_timeout;
```

Note that `RESET lock_timeout;` does not run if a statement fails mid-file.
In the `migrate` subcommand (`stdlib.OpenDBFromPool`), the connection returns
to the pool and exits when the command finishes; if you run SQL manually in a
persistent `psql` session, run `RESET lock_timeout;` after any failure.

### Recovering from an `INVALID` Index

If `CREATE INDEX CONCURRENTLY` fails midway (for example due to a lock timeout
or constraint conflict), PostgreSQL leaves an `INVALID` index behind.
Re-running `CREATE INDEX CONCURRENTLY IF NOT EXISTS` will then succeed as a
no-op while leaving the broken index in place.

Check for invalid indexes:

```sql
SELECT c.relname AS index_name, i.indisvalid
FROM pg_index i
JOIN pg_class c ON c.oid = i.indexrelid
WHERE NOT i.indisvalid;
```

Drop any invalid index concurrently, then re-run the index creation:

```sql
DROP INDEX CONCURRENTLY IF EXISTS idx_bookmarks_page_id;
```

### Checking Lock Contention

Before or during a migration, inspect active locks and waiting sessions:

```sql
SELECT pid, state, wait_event_type, wait_event, now() - query_start AS duration, query
FROM pg_stat_activity
WHERE datname = current_database()
  AND state <> 'idle'
ORDER BY duration DESC;
```

## Connection Pool Configuration

All `pgxpool` settings are optional. When unset, `pgxpool` defaults apply.

| Variable | Validation | Notes |
| --- | --- | --- |
| `DB_MAX_CONNS` | Positive `int32` | Unset keeps pgxpool default (`max(4, NumCPU())`). |
| `DB_MIN_CONNS` | Non-negative `int32` | Must be `<= DB_MAX_CONNS` when `DB_MAX_CONNS` is set. If `DB_MAX_CONNS` is unset, verify `DB_MIN_CONNS` does not exceed the pgxpool default (`max(4, NumCPU())`). |
| `DB_MAX_CONN_LIFETIME` | Positive Go duration (e.g. `1h`) | Zero and negative values are rejected. |
| `DB_MAX_CONN_IDLE_TIME` | Positive Go duration (e.g. `30m`) | Zero and negative values are rejected. |
| `DB_HEALTH_CHECK_PERIOD` | Positive Go duration (e.g. `1m`) | Zero and negative values are rejected. |

## Backup and Restore

Use PostgreSQL custom format (`-Fc`) so backups are compressed and restorable
with `pg_restore`.

### Backup

```sh
pg_dump -Fc --no-owner --no-acl -d "$DATABASE_URL" -f "vellichor-$(date -u +%Y%m%dT%H%M%SZ).dump"
```

Store backups outside the database host with encryption at rest and an explicit
retention policy.

### Restore and Verification

Always test restores against a scratch database before relying on a backup:

```sh
createdb vellichor_restore_check
pg_restore --no-owner --no-acl --exit-on-error -d vellichor_restore_check vellichor-YYYYMMDDTHHMMSSZ.dump
psql -d vellichor_restore_check -c "SELECT count(*) FROM users;"
dropdb vellichor_restore_check
```

## Observability (`/metrics`)

The backend exposes a lightweight Prometheus text exposition endpoint
(`text/plain; version=0.0.4; charset=utf-8`) using only the Go standard library.

### Configuration and Exposure

Set `METRICS_ADDR` (for example `127.0.0.1:9090` or `:9090` inside a private
container network) to enable the dedicated metrics listener. When unset, the
metrics server is disabled and `/metrics` is not exposed on the public API
listener. Do **not** route `METRICS_ADDR` through a public reverse proxy.

### Exposed Metrics

- `vellichor_db_pool_total_conns` (gauge)
- `vellichor_db_pool_acquired_conns` (gauge)
- `vellichor_db_pool_idle_conns` (gauge)
- `vellichor_db_pool_constructing_conns` (gauge)
- `vellichor_db_pool_max_conns` (gauge)
- `vellichor_db_pool_acquire_count_total` (counter)
- `vellichor_db_pool_acquire_duration_seconds_total` (counter)
- `vellichor_pagemeta_pages{status="pending|fetched|failed"}` (gauge) — queried
  on scrape via `CountPagesByMetaStatus` with a 1-second timeout. If the query
  fails or times out, the metric family is omitted and an error is logged so
  failures do not appear as zero counts. Note that `GROUP BY meta_status` scans
  all rows in `pages` (rows outside `pending` are not covered by a partial
  index).
- `vellichor_pagemeta_fetch_total{result="succeeded|failed_permanent|failed_retryable"}` (counter)
- `vellichor_ratelimit_rejected_total{method="...",path="..."}` (counter) — uses
  static rule `Method` and `Path` values only (bounded cardinality).
- `vellichor_cleanup_deleted_rows_total{target="orphan_pages|orphan_tags"}` (counter)
