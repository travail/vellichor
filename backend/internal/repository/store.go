// Package repository provides database access and transaction management
// built on top of the sqlc-generated queries.
package repository

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"

	db "github.com/travail/vellichor/backend/internal/db/sqlc"
)

// Store wraps a pgxpool.Pool and sqlc queries, exposing domain repository
// interfaces and a transaction helper.
type Store struct {
	pool    *pgxpool.Pool
	queries *db.Queries
	db.Querier
}

// NewStore returns a Store backed by pool.
func NewStore(pool *pgxpool.Pool) *Store {
	q := db.New(pool)
	return &Store{
		pool:    pool,
		queries: q,
		Querier: q,
	}
}

// Pool exposes the underlying connection pool for integration tests and
// infrastructure wiring (for example readiness probes).
func (s *Store) Pool() *pgxpool.Pool {
	return s.pool
}

// WithinTx runs fn inside a database transaction. If fn returns an error the
// transaction is rolled back; otherwise it is committed.
func (s *Store) WithinTx(ctx context.Context, fn func(q db.Querier) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	// After a successful Commit, Rollback is a no-op returning ErrTxClosed.
	defer func() { _ = tx.Rollback(ctx) }()

	if err := fn(s.queries.WithTx(tx)); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
