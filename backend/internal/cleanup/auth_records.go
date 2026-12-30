package cleanup

import (
	"context"
	"log"
	"time"
)

// authRecordDeleter is the subset of db.Querier that RunAuthRecords needs.
type authRecordDeleter interface {
	DeleteExpiredOrRevokedRefreshTokens(ctx context.Context) error
	DeleteExpiredOAuthStates(ctx context.Context) error
}

// RunAuthRecords deletes expired/stale refresh_tokens and expired oauth_states
// rows on a fixed interval until ctx is cancelled.
func RunAuthRecords(ctx context.Context, queries authRecordDeleter, interval time.Duration) {
	deleteAuthRecords(ctx, queries)

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			deleteAuthRecords(ctx, queries)
		}
	}
}

func deleteAuthRecords(ctx context.Context, queries authRecordDeleter) {
	if err := queries.DeleteExpiredOrRevokedRefreshTokens(ctx); err != nil {
		log.Printf("cleanup: delete expired refresh tokens: %v", err)
	}
	if err := queries.DeleteExpiredOAuthStates(ctx); err != nil {
		log.Printf("cleanup: delete expired oauth states: %v", err)
	}
}
