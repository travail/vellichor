package handler

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/travail/vellichor/backend/internal/api"
	"github.com/travail/vellichor/backend/internal/auth"
	"github.com/travail/vellichor/backend/internal/crypto"
	db "github.com/travail/vellichor/backend/internal/db/sqlc"
	"github.com/travail/vellichor/backend/internal/httpmw"
)

const invalidSessionMessage = "invalid or expired session"

func toAPIUser(u db.User) *api.User {
	return &api.User{
		ID:        u.ID,
		Name:      u.Name,
		CreatedAt: u.CreatedAt.Time,
		UpdatedAt: u.UpdatedAt.Time,
	}
}

// issueSession creates a new refresh token family in the DB and queues both
// HttpOnly session cookies on ctx.
func (h *Handler) issueSession(ctx context.Context, user db.User) (*api.User, error) {
	accessToken, err := h.tokens.Issue(user.ID)
	if err != nil {
		return nil, err
	}
	refreshToken, err := auth.GenerateRefreshToken()
	if err != nil {
		return nil, err
	}
	_, err = h.queries.CreateRefreshToken(ctx, db.CreateRefreshTokenParams{
		ID:        uuid.New(),
		FamilyID:  uuid.New(),
		UserID:    user.ID,
		TokenHash: crypto.HashToken(refreshToken),
		ExpiresAt: pgtype.Timestamptz{Time: time.Now().Add(h.sessionCfg.RefreshTTL), Valid: true},
	})
	if err != nil {
		return nil, err
	}
	if err := auth.SetSessionCookies(ctx, h.sessionCfg, accessToken, refreshToken); err != nil {
		return nil, err
	}
	return toAPIUser(user), nil
}

func (h *Handler) unauthorizedAndClearCookies(ctx context.Context) (api.RefreshSessionRes, error) {
	if err := auth.ClearSessionCookies(ctx, h.sessionCfg); err != nil {
		return nil, err
	}
	return &api.RefreshSessionUnauthorized{Message: invalidSessionMessage}, nil
}

// RefreshSession validates and rotates the refresh token carried in the
// vellichor_refresh HttpOnly cookie, issuing fresh access and refresh cookies.
func (h *Handler) RefreshSession(ctx context.Context) (api.RefreshSessionRes, error) {
	rawToken, ok := auth.RequestCookie(ctx, auth.RefreshCookieName)
	if !ok || rawToken == "" {
		return h.unauthorizedAndClearCookies(ctx)
	}

	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	q := db.New(tx)
	tokenHash := crypto.HashToken(rawToken)
	rt, err := q.GetRefreshTokenByHashForUpdate(ctx, tokenHash)
	if errors.Is(err, pgx.ErrNoRows) {
		return h.unauthorizedAndClearCookies(ctx)
	}
	if err != nil {
		return nil, err
	}

	if rt.RevokedAt.Valid || rt.ExpiresAt.Time.Before(time.Now()) {
		return h.unauthorizedAndClearCookies(ctx)
	}

	if rt.ConsumedAt.Valid {
		// Reuse of an already-rotated token: revoke the entire family.
		if err := q.RevokeRefreshTokenFamily(ctx, rt.FamilyID); err != nil {
			return nil, err
		}
		if err := tx.Commit(ctx); err != nil {
			return nil, err
		}
		return h.unauthorizedAndClearCookies(ctx)
	}

	affected, err := q.ConsumeRefreshToken(ctx, rt.ID)
	if err != nil {
		return nil, err
	}
	if affected == 0 {
		// Another concurrent request won the rotation; do not clear cookies so
		// we do not overwrite the winner's newly issued cookies.
		return &api.RefreshSessionUnauthorized{Message: invalidSessionMessage}, nil
	}

	user, err := q.GetUserByID(ctx, rt.UserID)
	if errors.Is(err, pgx.ErrNoRows) {
		if err := q.RevokeRefreshTokenFamily(ctx, rt.FamilyID); err != nil {
			return nil, err
		}
		if err := tx.Commit(ctx); err != nil {
			return nil, err
		}
		return h.unauthorizedAndClearCookies(ctx)
	}
	if err != nil {
		return nil, err
	}

	newAccess, err := h.tokens.Issue(user.ID)
	if err != nil {
		return nil, err
	}
	newRefresh, err := auth.GenerateRefreshToken()
	if err != nil {
		return nil, err
	}
	if _, err := q.CreateRefreshToken(ctx, db.CreateRefreshTokenParams{
		ID:        uuid.New(),
		FamilyID:  rt.FamilyID,
		UserID:    user.ID,
		TokenHash: crypto.HashToken(newRefresh),
		ExpiresAt: pgtype.Timestamptz{Time: time.Now().Add(h.sessionCfg.RefreshTTL), Valid: true},
	}); err != nil {
		return nil, err
	}

	if err := auth.SetSessionCookies(ctx, h.sessionCfg, newAccess, newRefresh); err != nil {
		return nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return toAPIUser(user), nil
}

// Logout revokes the current refresh token family (if a valid cookie is
// present) and clears both session cookies.
func (h *Handler) Logout(ctx context.Context) (api.LogoutRes, error) {
	if rawToken, ok := auth.RequestCookie(ctx, auth.RefreshCookieName); ok && rawToken != "" {
		tx, err := h.pool.Begin(ctx)
		if err != nil {
			return nil, err
		}
		defer func() { _ = tx.Rollback(ctx) }()

		q := db.New(tx)
		rt, err := q.GetRefreshTokenByHashForUpdate(ctx, crypto.HashToken(rawToken))
		if err == nil {
			if err := q.RevokeRefreshTokenFamily(ctx, rt.FamilyID); err != nil {
				return nil, err
			}
			if err := tx.Commit(ctx); err != nil {
				return nil, err
			}
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
	}

	if err := auth.ClearSessionCookies(ctx, h.sessionCfg); err != nil {
		slog.ErrorContext(ctx, "failed to clear session cookies on logout",
			"request_id", httpmw.RequestIDFromContext(ctx),
			"error", err,
		)
		return nil, err
	}
	return &api.LogoutNoContent{}, nil
}
