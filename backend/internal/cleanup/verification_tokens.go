// Package cleanup runs periodic background maintenance tasks.
package cleanup

import (
	"context"
	"log"
	"time"
)

// verificationTokenDeleter is the subset of db.Querier that
// RunVerificationTokens needs.
type verificationTokenDeleter interface {
	DeleteExpiredVerificationTokens(ctx context.Context) error
}

// RunVerificationTokens deletes expired rows from verification_tokens on a
// fixed interval, until ctx is cancelled. It runs one pass immediately, then
// again every interval; it is meant to be started in its own goroutine.
func RunVerificationTokens(ctx context.Context, queries verificationTokenDeleter, interval time.Duration) {
	deleteExpired(ctx, queries)

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			deleteExpired(ctx, queries)
		}
	}
}

func deleteExpired(ctx context.Context, queries verificationTokenDeleter) {
	if err := queries.DeleteExpiredVerificationTokens(ctx); err != nil {
		log.Printf("cleanup: delete expired verification tokens: %v", err)
	}
}
