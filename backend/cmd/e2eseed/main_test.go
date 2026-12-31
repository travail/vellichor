package main

import (
	"context"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestCleanupTestUserData(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		if os.Getenv("CI") != "" {
			t.Fatal("TEST_DATABASE_URL is not set, but it is required under CI")
		}
		t.Skip("TEST_DATABASE_URL not set, skipping integration test (run \"make test\")")
	}
	if err := requireTestDatabase(dsn); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("pgxpool.New: %v", err)
	}
	t.Cleanup(pool.Close)

	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("pool.Begin: %v", err)
	}
	t.Cleanup(func() { _ = tx.Rollback(ctx) })

	suffix := uuid.NewString()[:8]
	targetUserID := uuid.New()
	otherUserID := uuid.New()
	orphanPageID := uuid.New()
	sharedPageID := uuid.New()
	orphanTagID := uuid.New()
	sharedTagID := uuid.New()
	targetOrphanBMID := uuid.New()
	targetSharedBMID := uuid.New()
	otherSharedBMID := uuid.New()

	for _, u := range []struct {
		id    uuid.UUID
		name  string
		email string
	}{
		{targetUserID, "e2e-clean-target-" + suffix, "e2e-clean-target-" + suffix + "@example.com"},
		{otherUserID, "e2e-clean-other-" + suffix, "e2e-clean-other-" + suffix + "@example.com"},
	} {
		if _, err := tx.Exec(ctx,
			"INSERT INTO users (id, name, email, password_hash) VALUES ($1, $2, $3, $4)",
			u.id, u.name, u.email, pgtype.Text{String: "hash", Valid: true},
		); err != nil {
			t.Fatalf("insert user %s: %v", u.name, err)
		}
	}

	if _, err := tx.Exec(ctx,
		"INSERT INTO refresh_tokens (id, family_id, user_id, token_hash, expires_at) VALUES ($1, $2, $3, $4, NOW() + INTERVAL '1 day')",
		uuid.New(), uuid.New(), targetUserID, "hash-"+suffix,
	); err != nil {
		t.Fatalf("insert refresh token: %v", err)
	}

	for _, p := range []struct {
		id  uuid.UUID
		url string
	}{
		{orphanPageID, "https://orphan-" + suffix + ".example.com/"},
		{sharedPageID, "https://shared-" + suffix + ".example.com/"},
	} {
		if _, err := tx.Exec(ctx, "INSERT INTO pages (id, url) VALUES ($1, $2)", p.id, p.url); err != nil {
			t.Fatalf("insert page %s: %v", p.url, err)
		}
	}

	for _, tg := range []struct {
		id   uuid.UUID
		name string
	}{
		{orphanTagID, "orphan-tag-" + suffix},
		{sharedTagID, "shared-tag-" + suffix},
	} {
		if _, err := tx.Exec(ctx, "INSERT INTO tags (id, name) VALUES ($1, $2)", tg.id, tg.name); err != nil {
			t.Fatalf("insert tag %s: %v", tg.name, err)
		}
	}

	for _, bm := range []struct {
		id     uuid.UUID
		userID uuid.UUID
		pageID uuid.UUID
	}{
		{targetOrphanBMID, targetUserID, orphanPageID},
		{targetSharedBMID, targetUserID, sharedPageID},
		{otherSharedBMID, otherUserID, sharedPageID},
	} {
		if _, err := tx.Exec(ctx, "INSERT INTO bookmarks (id, user_id, page_id) VALUES ($1, $2, $3)", bm.id, bm.userID, bm.pageID); err != nil {
			t.Fatalf("insert bookmark: %v", err)
		}
	}

	for _, bt := range []struct {
		bmID  uuid.UUID
		tagID uuid.UUID
	}{
		{targetOrphanBMID, orphanTagID},
		{targetSharedBMID, sharedTagID},
		{otherSharedBMID, sharedTagID},
	} {
		if _, err := tx.Exec(ctx, "INSERT INTO bookmark_tags (bookmark_id, tag_id) VALUES ($1, $2)", bt.bmID, bt.tagID); err != nil {
			t.Fatalf("insert bookmark_tag: %v", err)
		}
	}

	if err := cleanupTestUserData(ctx, tx, targetUserID); err != nil {
		t.Fatalf("cleanupTestUserData() error = %v", err)
	}

	assertCount := func(label, query string, want int, args ...any) {
		t.Helper()
		var got int
		if err := tx.QueryRow(ctx, query, args...).Scan(&got); err != nil {
			t.Fatalf("count %s: %v", label, err)
		}
		if got != want {
			t.Errorf("%s count = %d, want %d", label, got, want)
		}
	}

	assertCount("target refresh_tokens", "SELECT COUNT(*) FROM refresh_tokens WHERE user_id = $1", 0, targetUserID)
	assertCount("target bookmarks", "SELECT COUNT(*) FROM bookmarks WHERE user_id = $1", 0, targetUserID)
	assertCount("orphan page", "SELECT COUNT(*) FROM pages WHERE id = $1", 0, orphanPageID)
	assertCount("shared page", "SELECT COUNT(*) FROM pages WHERE id = $1", 1, sharedPageID)
	assertCount("orphan tag", "SELECT COUNT(*) FROM tags WHERE id = $1", 0, orphanTagID)
	assertCount("shared tag", "SELECT COUNT(*) FROM tags WHERE id = $1", 1, sharedTagID)
}
