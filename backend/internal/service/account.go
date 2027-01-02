package service

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"golang.org/x/crypto/bcrypt"

	"github.com/travail/vellichor/backend/internal/auth"
	"github.com/travail/vellichor/backend/internal/crypto"
	db "github.com/travail/vellichor/backend/internal/db/sqlc"
	"github.com/travail/vellichor/backend/internal/repository"
)

// GetMyAccount returns private account details for userID or ErrUserNotFound.
func (s *AuthService) GetMyAccount(ctx context.Context, userID uuid.UUID) (Account, error) {
	u, err := s.repo.GetUserByID(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Account{}, ErrUserNotFound
	}
	if err != nil {
		return Account{}, err
	}
	return accountToDomain(u), nil
}

// UpdateUsername updates the authenticated user's name. Submitting the current
// name is a no-op that returns the existing user.
func (s *AuthService) UpdateUsername(ctx context.Context, userID uuid.UUID, name string) (User, error) {
	if err := ValidateUsername(name); err != nil {
		return User{}, invalidInput("invalid name: " + err.Error())
	}

	u, err := s.repo.GetUserByID(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrUserNotFound
	}
	if err != nil {
		return User{}, err
	}
	if u.Name == name {
		return userToDomain(u), nil
	}

	if _, err := s.repo.GetUserByName(ctx, name); err == nil {
		return User{}, conflict("name already in use")
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return User{}, err
	}

	updated, err := s.repo.UpdateUserName(ctx, db.UpdateUserNameParams{
		ID:   userID,
		Name: name,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrUserNotFound
	}
	if err != nil {
		if repository.IsUniqueViolation(err, "") {
			return User{}, conflict("name already in use")
		}
		return User{}, err
	}
	return userToDomain(updated), nil
}

// DeleteAccount verifies the caller's password (when password authentication is
// configured) or confirmName (for Google-only accounts), then deletes the user
// row. Related bookmarks, bookmark_tags, refresh_tokens, and user-bound
// verification_tokens are removed by ON DELETE CASCADE.
func (s *AuthService) DeleteAccount(ctx context.Context, userID uuid.UUID, password, confirmName string) error {
	u, err := s.repo.GetUserByID(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrUserNotFound
	}
	if err != nil {
		return err
	}

	if u.PasswordHash.Valid {
		if err := verifyUserPassword(u.PasswordHash.String, password); err != nil {
			return err
		}
	} else if confirmName != u.Name {
		return invalidInput("confirmation name does not match current user name")
	}

	affected, err := s.repo.DeleteUser(ctx, userID)
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrUserNotFound
	}
	return nil
}

// RequestEmailChange verifies the caller's password (when configured),
// validates newEmail, and replaces any pending email_change token for the user.
// Email delivery itself is deferred to issue #67.
func (s *AuthService) RequestEmailChange(ctx context.Context, userID uuid.UUID, rawNewEmail, password string) error {
	u, err := s.repo.GetUserByID(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrUserNotFound
	}
	if err != nil {
		return err
	}

	if u.PasswordHash.Valid {
		if err := verifyUserPassword(u.PasswordHash.String, password); err != nil {
			return err
		}
	}

	newEmail, err := validateAndNormalizeEmail(rawNewEmail)
	if err != nil {
		return invalidInput(err.Error())
	}
	if newEmail == u.Email {
		return invalidInput("new email must be different from current email")
	}

	if _, err := s.repo.GetUserByEmail(ctx, newEmail); err == nil {
		// Silently succeed to match SignUp and RequestPasswordReset and prevent email enumeration.
		return nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}

	token, err := s.emailCipher.Encrypt(newEmail, crypto.PurposeEmailChange)
	if err != nil {
		return err
	}

	return s.replaceUserVerificationToken(ctx, userID, tokenPurposeEmailChange, token)
}

// ConfirmEmailChange validates the email_change token belongs to userID,
// updates users.email, deletes all verification tokens for userID, and revokes
// all refresh tokens for userID inside one transaction.
func (s *AuthService) ConfirmEmailChange(ctx context.Context, userID uuid.UUID, token string) error {
	vt, ok, err := s.lookupVerificationToken(ctx, s.repo, token, tokenPurposeEmailChange)
	if err != nil {
		return err
	}
	if !ok || !vt.UserID.Valid || vt.UserID.Bytes != userID {
		return ErrInvalidToken
	}

	rawEmail, err := s.emailCipher.Decrypt(token, crypto.PurposeEmailChange)
	if err != nil {
		return ErrInvalidToken
	}
	newEmail, err := validateAndNormalizeEmail(rawEmail)
	if err != nil {
		return invalidInput(err.Error())
	}

	return s.consumeUserVerificationToken(ctx, token, tokenPurposeEmailChange, &userID, func(q db.Querier, uid uuid.UUID) error {
		if existing, txErr := q.GetUserByEmail(ctx, newEmail); txErr == nil {
			if existing.ID != uid {
				return conflict("email already in use")
			}
		} else if !errors.Is(txErr, pgx.ErrNoRows) {
			return txErr
		}

		if _, txErr := q.UpdateUserEmail(ctx, db.UpdateUserEmailParams{
			ID:    uid,
			Email: newEmail,
		}); txErr != nil {
			if errors.Is(txErr, pgx.ErrNoRows) {
				return ErrInvalidToken
			}
			if repository.IsUniqueViolation(txErr, "") {
				return conflict("email already in use")
			}
			return txErr
		}
		return nil
	})
}

// RequestPasswordReset creates a password_reset token for a password-enabled
// account, replacing any prior password_reset token for that user. It returns
// nil for unknown or Google-only accounts to prevent email enumeration.
// Email delivery itself is deferred to issue #67.
func (s *AuthService) RequestPasswordReset(ctx context.Context, rawEmail string) error {
	email, err := validateAndNormalizeEmail(rawEmail)
	if err != nil {
		return invalidInput(err.Error())
	}

	u, err := s.repo.GetUserByEmail(ctx, email)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if !u.PasswordHash.Valid {
		return nil
	}

	token, err := auth.GenerateRefreshToken()
	if err != nil {
		return err
	}

	return s.replaceUserVerificationToken(ctx, u.ID, tokenPurposePasswordReset, token)
}

// ConfirmPasswordReset validates the token and new password outside the
// transaction, hashes the password outside the transaction, then updates the
// password hash, deletes all verification tokens for the user, and revokes all
// refresh tokens atomically.
func (s *AuthService) ConfirmPasswordReset(ctx context.Context, token, password string) error {
	if _, ok, err := s.lookupVerificationToken(ctx, s.repo, token, tokenPurposePasswordReset); err != nil {
		return err
	} else if !ok {
		return ErrInvalidToken
	}

	if err := ValidatePassword(password); err != nil {
		return invalidInput("invalid password: " + err.Error())
	}

	passwordHash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}

	return s.consumeUserVerificationToken(ctx, token, tokenPurposePasswordReset, nil, func(q db.Querier, userID uuid.UUID) error {
		if _, txErr := q.UpdateUserPassword(ctx, db.UpdateUserPasswordParams{
			ID:           userID,
			PasswordHash: pgtype.Text{String: string(passwordHash), Valid: true},
		}); txErr != nil {
			if errors.Is(txErr, pgx.ErrNoRows) {
				return ErrInvalidToken
			}
			return txErr
		}
		return nil
	})
}

func (s *AuthService) replaceUserVerificationToken(ctx context.Context, userID uuid.UUID, purpose, token string) error {
	pgUserID := pgtype.UUID{Bytes: userID, Valid: true}
	return s.repo.WithinTx(ctx, func(q db.Querier) error {
		if err := q.DeleteUserVerificationTokensByPurpose(ctx, db.DeleteUserVerificationTokensByPurposeParams{
			UserID:  pgUserID,
			Purpose: purpose,
		}); err != nil {
			return err
		}
		_, err := q.CreateVerificationToken(ctx, db.CreateVerificationTokenParams{
			ID:        uuid.New(),
			TokenHash: crypto.HashToken(token),
			Purpose:   purpose,
			UserID:    pgUserID,
			EmailHash: pgtype.Text{},
			ExpiresAt: pgtype.Timestamptz{Time: time.Now().Add(verificationTokenTTL), Valid: true},
		})
		return err
	})
}

func (s *AuthService) consumeUserVerificationToken(
	ctx context.Context,
	token string,
	purpose string,
	expectedUserID *uuid.UUID,
	apply func(q db.Querier, userID uuid.UUID) error,
) error {
	return s.repo.WithinTx(ctx, func(q db.Querier) error {
		vt, ok, txErr := s.lookupVerificationToken(ctx, q, token, purpose)
		if txErr != nil {
			return txErr
		}
		if !ok || !vt.UserID.Valid {
			return ErrInvalidToken
		}
		userID := uuid.UUID(vt.UserID.Bytes)
		if expectedUserID != nil && userID != *expectedUserID {
			return ErrInvalidToken
		}

		// Consume the presented token first to guard against concurrent redemption.
		affected, txErr := q.DeleteVerificationToken(ctx, vt.ID)
		if txErr != nil {
			return txErr
		}
		if affected == 0 {
			return ErrInvalidToken
		}

		if txErr := apply(q, userID); txErr != nil {
			return txErr
		}

		if txErr := q.DeleteUserVerificationTokens(ctx, vt.UserID); txErr != nil {
			return txErr
		}
		return q.RevokeUserRefreshTokens(ctx, userID)
	})
}

func verifyUserPassword(passwordHash, password string) error {
	if password == "" {
		return ErrInvalidPassword
	}
	err := bcrypt.CompareHashAndPassword([]byte(passwordHash), []byte(password))
	if errors.Is(err, bcrypt.ErrMismatchedHashAndPassword) {
		return ErrInvalidPassword
	}
	return err
}

// LinkGoogle verifies the OAuth state and code, then links the verified Google
// account to userID without changing the user's email address.
func (s *AuthService) LinkGoogle(ctx context.Context, userID uuid.UUID, state, code, cookieNonce string) (Account, error) {
	profile, err := s.verifyGoogleCallbackState(ctx, state, code, cookieNonce)
	if err != nil {
		return Account{}, err
	}
	if !profile.EmailVerified {
		return Account{}, ErrGoogleRejected
	}

	u, err := s.repo.GetUserByID(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Account{}, ErrUserNotFound
	}
	if err != nil {
		return Account{}, err
	}
	if u.GoogleSub.Valid {
		if u.GoogleSub.String == profile.Sub {
			return accountToDomain(u), nil
		}
		return Account{}, conflict("another Google account is already linked")
	}

	if existing, err := s.repo.GetUserByGoogleSub(ctx, pgtype.Text{String: profile.Sub, Valid: true}); err == nil {
		if existing.ID == userID {
			return accountToDomain(existing), nil
		}
		return Account{}, conflict("Google account is already linked to another user")
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return Account{}, err
	}

	linked, err := s.repo.LinkGoogleSub(ctx, db.LinkGoogleSubParams{
		ID:        userID,
		GoogleSub: pgtype.Text{String: profile.Sub, Valid: true},
	})
	if errors.Is(err, pgx.ErrNoRows) || repository.IsUniqueViolation(err, "") {
		current, curErr := s.repo.GetUserByID(ctx, userID)
		if errors.Is(curErr, pgx.ErrNoRows) {
			return Account{}, ErrUserNotFound
		}
		if curErr != nil {
			return Account{}, curErr
		}
		if current.GoogleSub.Valid && current.GoogleSub.String == profile.Sub {
			return accountToDomain(current), nil
		}
		return Account{}, conflict("Google account link conflict")
	}
	if err != nil {
		return Account{}, err
	}
	return accountToDomain(linked), nil
}

// UnlinkGoogle removes the linked Google account from userID after verifying
// that a password is configured and currentPassword matches.
func (s *AuthService) UnlinkGoogle(ctx context.Context, userID uuid.UUID, password string) error {
	u, err := s.repo.GetUserByID(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrUserNotFound
	}
	if err != nil {
		return err
	}
	if !u.PasswordHash.Valid {
		return conflict("cannot unlink Google without a password")
	}
	if err := verifyUserPassword(u.PasswordHash.String, password); err != nil {
		return err
	}
	if !u.GoogleSub.Valid {
		return nil
	}
	if _, err := s.repo.UnlinkGoogleSub(ctx, userID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrUserNotFound
		}
		return err
	}
	return nil
}

// SetPassword sets or updates the user's password, invalidates pending
// password_reset tokens, and revokes all other sessions while keeping the
// current session alive when currentSessionID is present.
func (s *AuthService) SetPassword(ctx context.Context, userID uuid.UUID, currentSessionID *uuid.UUID, currentPassword, newPassword string) (SessionUpdateResult, error) {
	u, err := s.repo.GetUserByID(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return SessionUpdateResult{}, ErrUserNotFound
	}
	if err != nil {
		return SessionUpdateResult{}, err
	}

	if u.PasswordHash.Valid {
		if err := verifyUserPassword(u.PasswordHash.String, currentPassword); err != nil {
			return SessionUpdateResult{}, err
		}
	}
	if err := ValidatePassword(newPassword); err != nil {
		return SessionUpdateResult{}, invalidInput("invalid password: " + err.Error())
	}

	passwordHash, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return SessionUpdateResult{}, err
	}

	hasSession := currentSessionID != nil && *currentSessionID != uuid.Nil
	var updatedTokenVersion int32
	err = s.repo.WithinTx(ctx, func(q db.Querier) error {
		updated, txErr := q.UpdateUserPassword(ctx, db.UpdateUserPasswordParams{
			ID:           userID,
			PasswordHash: pgtype.Text{String: string(passwordHash), Valid: true},
		})
		if txErr != nil {
			if errors.Is(txErr, pgx.ErrNoRows) {
				return ErrUserNotFound
			}
			return txErr
		}
		updatedTokenVersion = updated.TokenVersion

		if txErr := q.DeleteUserVerificationTokensByPurpose(ctx, db.DeleteUserVerificationTokensByPurposeParams{
			UserID:  pgtype.UUID{Bytes: userID, Valid: true},
			Purpose: tokenPurposePasswordReset,
		}); txErr != nil {
			return txErr
		}

		if hasSession {
			return q.RevokeOtherUserRefreshTokens(ctx, db.RevokeOtherUserRefreshTokensParams{
				UserID:   userID,
				FamilyID: *currentSessionID,
			})
		}
		return q.RevokeUserRefreshTokens(ctx, userID)
	})
	if err != nil {
		return SessionUpdateResult{}, err
	}

	if !hasSession {
		return SessionUpdateResult{ClearCookies: true}, nil
	}
	newAccess, err := s.tokens.IssueSession(userID, updatedTokenVersion, *currentSessionID)
	if err != nil {
		return SessionUpdateResult{}, err
	}
	return SessionUpdateResult{NewAccessToken: newAccess}, nil
}

// ListSessions returns active login sessions for userID.
func (s *AuthService) ListSessions(ctx context.Context, userID uuid.UUID, currentSessionID *uuid.UUID) ([]Session, error) {
	rows, err := s.repo.ListActiveSessionsByUserID(ctx, userID)
	if err != nil {
		return nil, err
	}
	sessions := make([]Session, 0, len(rows))
	for _, r := range rows {
		isCurrent := currentSessionID != nil && *currentSessionID != uuid.Nil && r.FamilyID == *currentSessionID
		sessions = append(sessions, Session{
			ID:           r.FamilyID,
			UserAgent:    r.UserAgent,
			IPAddress:    r.IpAddress,
			CreatedAt:    r.CreatedAt.Time,
			LastActiveAt: r.LastActiveAt.Time,
			ExpiresAt:    r.ExpiresAt.Time,
			IsCurrent:    isCurrent,
		})
	}
	return sessions, nil
}

// RevokeSession revokes an active session family for userID.
func (s *AuthService) RevokeSession(ctx context.Context, userID, familyID uuid.UUID, currentSessionID *uuid.UUID) (SessionUpdateResult, error) {
	hasCurrent := currentSessionID != nil && *currentSessionID != uuid.Nil
	keepCurrent := hasCurrent && familyID != *currentSessionID
	var newVersion int32

	err := s.repo.WithinTx(ctx, func(q db.Querier) error {
		affected, txErr := q.RevokeActiveRefreshTokenFamily(ctx, db.RevokeActiveRefreshTokenFamilyParams{
			UserID:   userID,
			FamilyID: familyID,
		})
		if txErr != nil {
			return txErr
		}
		if affected == 0 {
			return ErrSessionNotFound
		}
		if txErr := q.IncrementUserTokenVersion(ctx, userID); txErr != nil {
			return txErr
		}
		if keepCurrent {
			ver, txErr := q.GetUserTokenVersion(ctx, userID)
			if txErr != nil {
				return txErr
			}
			newVersion = ver
		}
		return nil
	})
	if err != nil {
		return SessionUpdateResult{}, err
	}

	if !keepCurrent {
		return SessionUpdateResult{ClearCookies: true}, nil
	}
	newAccess, err := s.tokens.IssueSession(userID, newVersion, *currentSessionID)
	if err != nil {
		return SessionUpdateResult{}, err
	}
	return SessionUpdateResult{NewAccessToken: newAccess}, nil
}

// RevokeOtherSessions revokes all active sessions except currentSessionID.
func (s *AuthService) RevokeOtherSessions(ctx context.Context, userID uuid.UUID, currentSessionID *uuid.UUID) (SessionUpdateResult, error) {
	hasCurrent := currentSessionID != nil && *currentSessionID != uuid.Nil
	var newVersion int32

	err := s.repo.WithinTx(ctx, func(q db.Querier) error {
		if hasCurrent {
			if txErr := q.RevokeOtherUserRefreshTokens(ctx, db.RevokeOtherUserRefreshTokensParams{
				UserID:   userID,
				FamilyID: *currentSessionID,
			}); txErr != nil {
				return txErr
			}
		} else {
			if txErr := q.RevokeUserRefreshTokens(ctx, userID); txErr != nil {
				return txErr
			}
		}
		if txErr := q.IncrementUserTokenVersion(ctx, userID); txErr != nil {
			return txErr
		}
		if hasCurrent {
			ver, txErr := q.GetUserTokenVersion(ctx, userID)
			if txErr != nil {
				return txErr
			}
			newVersion = ver
		}
		return nil
	})
	if err != nil {
		return SessionUpdateResult{}, err
	}

	if !hasCurrent {
		return SessionUpdateResult{ClearCookies: true}, nil
	}
	newAccess, err := s.tokens.IssueSession(userID, newVersion, *currentSessionID)
	if err != nil {
		return SessionUpdateResult{}, err
	}
	return SessionUpdateResult{NewAccessToken: newAccess}, nil
}

func accountToDomain(u db.User) Account {
	return Account{
		ID:          u.ID,
		Name:        u.Name,
		Email:       u.Email,
		HasPassword: u.PasswordHash.Valid,
		HasGoogle:   u.GoogleSub.Valid,
		CreatedAt:   u.CreatedAt.Time,
		UpdatedAt:   u.UpdatedAt.Time,
	}
}
