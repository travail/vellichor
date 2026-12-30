package handler

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"

	"github.com/travail/vellichor/backend/internal/api"
	db "github.com/travail/vellichor/backend/internal/db/sqlc"
)

// dummyPasswordHash is a pre-generated bcrypt hash (cost bcrypt.DefaultCost,
// the same cost SignUp uses). SignIn compares against it when no real hash is
// available so a failed login costs about the same time whether or not the
// email address exists. It is a constant rather than computed at startup or
// on first use, so no request pays a one-off extra cost and there is no
// generation error to handle.
const dummyPasswordHash = "$2a$10$dIHPNAMBUOnrlpdU3r10juO67bzdqzKm3CZk56ef7ETCjCpyPelxm"

// signInFailureMessage is returned for every kind of failed login (unknown
// email, wrong password, account without a password) so callers cannot tell
// them apart.
const signInFailureMessage = "invalid email or password"

// SignIn verifies an email address and password and issues session cookies.
func (h *Handler) SignIn(ctx context.Context, req *api.SignInInput) (api.SignInRes, error) {
	user, ok, err := h.findUserByEmail(ctx, req.Email)
	if err != nil {
		return nil, err
	}

	if !ok || !user.PasswordHash.Valid {
		// Spend the same bcrypt time as a real comparison; the result is
		// irrelevant, so any error is ignored.
		_ = bcrypt.CompareHashAndPassword([]byte(dummyPasswordHash), []byte(req.Password))
		return &api.SignInUnauthorized{Message: signInFailureMessage}, nil
	}

	err = bcrypt.CompareHashAndPassword([]byte(user.PasswordHash.String), []byte(req.Password))
	if errors.Is(err, bcrypt.ErrMismatchedHashAndPassword) {
		return &api.SignInUnauthorized{Message: signInFailureMessage}, nil
	}
	if err != nil {
		// A malformed stored hash is a server-side data problem, not a
		// failed login; surface it as a 500 so it does not go unnoticed.
		return nil, err
	}

	userResp, err := h.issueSession(ctx, user)
	if err != nil {
		return nil, err
	}
	return userResp, nil
}

// findUserByEmail looks up a user by email address. It is the single place
// SignIn resolves an email to a user, so the matching strategy can be changed
// in one spot (for example if issue #5 introduces a blind index).
func (h *Handler) findUserByEmail(ctx context.Context, email string) (db.User, bool, error) {
	if !isCleanEmail(email) {
		return db.User{}, false, nil
	}
	user, err := h.queries.GetUserByEmail(ctx, normalizeEmail(email))
	if errors.Is(err, pgx.ErrNoRows) {
		return db.User{}, false, nil
	}
	if err != nil {
		return db.User{}, false, err
	}
	return user, true, nil
}
