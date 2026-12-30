package handler

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"golang.org/x/crypto/bcrypt"

	"github.com/travail/vellichor/backend/internal/api"
	"github.com/travail/vellichor/backend/internal/crypto"
	db "github.com/travail/vellichor/backend/internal/db/sqlc"
	"github.com/travail/vellichor/backend/internal/httpmw"
)

// verificationTokenTTL is how long a signup verification token stays valid.
const verificationTokenTTL = time.Hour

// SignUp starts the signup flow. It stores a hashed, time-limited
// verification token that embeds the AES-256-GCM encrypted email; it does
// not send an email, delivering the verification link is out of scope for
// this issue.
func (h *Handler) SignUp(ctx context.Context, req *api.SignUpInput) (api.SignUpRes, error) {
	email, err := validateAndNormalizeEmail(req.Email)
	if err != nil {
		return &api.SignUpBadRequest{Message: err.Error()}, nil
	}

	if _, err := h.queries.GetUserByEmail(ctx, email); err == nil {
		// Return 204 for existing emails as well to prevent email enumeration.
		return &api.SignUpNoContent{}, nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}

	token, err := h.emailCipher.Encrypt(email)
	if err != nil {
		return nil, err
	}

	_, err = h.queries.CreateVerificationToken(ctx, db.CreateVerificationTokenParams{
		ID:        uuid.New(),
		TokenHash: crypto.HashToken(token),
		ExpiresAt: pgtype.Timestamptz{Time: time.Now().Add(verificationTokenTTL), Valid: true},
	})
	if err != nil {
		return nil, err
	}

	return &api.SignUpNoContent{}, nil
}

// VerifyEmail checks that a signup verification token exists and has not
// expired, and returns the email address embedded in it. The token is not
// consumed here; CompleteSignUp consumes it.
func (h *Handler) VerifyEmail(ctx context.Context, params api.VerifyEmailParams) (api.VerifyEmailRes, error) {
	_, ok, err := h.lookupVerificationToken(ctx, params.Token)
	if err != nil {
		return nil, err
	}
	if !ok {
		return &api.VerifyEmailBadRequest{Message: "invalid or expired token"}, nil
	}

	email, err := h.emailCipher.Decrypt(params.Token)
	if err != nil {
		return nil, err
	}
	return &api.VerifyEmailResult{Email: normalizeEmail(email)}, nil
}

// CompleteSignUp verifies the signup token, creates the user record, and
// issues session cookies.
func (h *Handler) CompleteSignUp(ctx context.Context, req *api.CompleteSignUpInput) (api.CompleteSignUpRes, error) {
	vt, ok, err := h.lookupVerificationToken(ctx, req.Token)
	if err != nil {
		return nil, err
	}
	if !ok {
		return &api.CompleteSignUpBadRequest{Message: "invalid or expired token"}, nil
	}

	if err := ValidateUsername(req.Name); err != nil {
		return &api.CompleteSignUpBadRequest{Message: "invalid name: " + err.Error()}, nil
	}

	if err := ValidatePassword(req.Password); err != nil {
		return &api.CompleteSignUpBadRequest{Message: "invalid password: " + err.Error()}, nil
	}

	rawEmail, err := h.emailCipher.Decrypt(req.Token)
	if err != nil {
		return nil, err
	}
	email, err := validateAndNormalizeEmail(rawEmail)
	if err != nil {
		return &api.CompleteSignUpBadRequest{Message: err.Error()}, nil
	}

	if _, err := h.queries.GetUserByEmail(ctx, email); err == nil {
		return &api.CompleteSignUpConflict{Message: "email already in use"}, nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	if _, err := h.queries.GetUserByName(ctx, req.Name); err == nil {
		return &api.CompleteSignUpConflict{Message: "name already in use"}, nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}

	passwordHash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		return nil, err
	}

	user, err := h.queries.CreateUser(ctx, db.CreateUserParams{
		ID:           uuid.New(),
		Name:         req.Name,
		Email:        email,
		PasswordHash: pgtype.Text{String: string(passwordHash), Valid: true},
		GoogleSub:    pgtype.Text{},
	})
	if err != nil {
		if isUniqueViolation(err, "") {
			return &api.CompleteSignUpConflict{Message: "name or email already in use"}, nil
		}
		return nil, err
	}

	// Best-effort cleanup: if this fails, the token remains in the table
	// until it expires, but a stale email->email dup check above prevents
	// it from ever being replayed into a second account.
	if err := h.queries.DeleteVerificationToken(ctx, vt.ID); err != nil {
		slog.ErrorContext(ctx, "failed to delete verification token",
			"request_id", httpmw.RequestIDFromContext(ctx),
			"token_id", vt.ID,
			"error", err,
		)
	}

	userResp, err := h.issueSession(ctx, user)
	if err != nil {
		return nil, err
	}
	return userResp, nil
}

// lookupVerificationToken hashes token and looks up the matching
// verification_tokens row, treating a missing or expired token identically
// so callers cannot distinguish the two.
func (h *Handler) lookupVerificationToken(ctx context.Context, token string) (db.VerificationToken, bool, error) {
	vt, err := h.queries.GetVerificationTokenByHash(ctx, crypto.HashToken(token))
	if errors.Is(err, pgx.ErrNoRows) {
		return db.VerificationToken{}, false, nil
	}
	if err != nil {
		return db.VerificationToken{}, false, err
	}
	if vt.ExpiresAt.Time.Before(time.Now()) {
		return db.VerificationToken{}, false, nil
	}
	return vt, true, nil
}
