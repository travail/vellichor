package repository

import (
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
)

// uniqueViolation is the PostgreSQL error code for a unique constraint
// violation (23505).
const uniqueViolation = "23505"

// BookmarksUserPageKey is the unique constraint on bookmarks(user_id, page_id)
// added by migration 00007. Its violation means the user has already
// bookmarked the page.
const BookmarksUserPageKey = "bookmarks_user_id_page_id_key"

// IsUniqueViolation reports whether err is a PostgreSQL unique constraint
// violation (23505). When constraint is non-empty, it also requires the
// violated constraint name to match.
func IsUniqueViolation(err error, constraint string) bool {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != uniqueViolation {
		return false
	}
	return constraint == "" || pgErr.ConstraintName == constraint
}
