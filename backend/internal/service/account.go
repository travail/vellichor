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
		return conflict("email already in use")
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}

	token, err := s.emailCipher.Encrypt(newEmail)
	if err != nil {
		return err
	}

	pgUserID := pgtype.UUID{Bytes: userID, Valid: true}
	return s.repo.WithinTx(ctx, func(q db.Querier) error {
		if txErr := q.DeleteUserVerificationTokensByPurpose(ctx, db.DeleteUserVerificationTokensByPurposeParams{
			UserID:  pgUserID,
			Purpose: tokenPurposeEmailChange,
		}); txErr != nil {
			return txErr
		}
		_, txErr := q.CreateVerificationToken(ctx, db.CreateVerificationTokenParams{
			ID:        uuid.New(),
			TokenHash: crypto.HashToken(token),
			Purpose:   tokenPurposeEmailChange,
			UserID:    pgUserID,
			ExpiresAt: pgtype.Timestamptz{Time: time.Now().Add(verificationTokenTTL), Valid: true},
		})
		return txErr
	})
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

	rawEmail, err := s.emailCipher.Decrypt(token)
	if err != nil {
		return ErrInvalidToken
	}
	newEmail, err := validateAndNormalizeEmail(rawEmail)
	if err != nil {
		return invalidInput(err.Error())
	}

	pgUserID := pgtype.UUID{Bytes: userID, Valid: true}
	return s.repo.WithinTx(ctx, func(q db.Querier) error {
		locked, ok, txErr := s.lookupVerificationToken(ctx, q, token, tokenPurposeEmailChange)
		if txErr != nil {
			return txErr
		}
		if !ok || !locked.UserID.Valid || locked.UserID.Bytes != userID {
			return ErrInvalidToken
		}

		if existing, txErr := q.GetUserByEmail(ctx, newEmail); txErr == nil {
			if existing.ID != userID {
				return conflict("email already in use")
			}
		} else if !errors.Is(txErr, pgx.ErrNoRows) {
			return txErr
		}

		// Consume the presented token first to guard against concurrent redemption.
		affected, txErr := q.DeleteVerificationToken(ctx, locked.ID)
		if txErr != nil {
			return txErr
		}
		if affected == 0 {
			return ErrInvalidToken
		}

		if _, txErr := q.UpdateUserEmail(ctx, db.UpdateUserEmailParams{
			ID:    userID,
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

		if txErr := q.DeleteUserVerificationTokens(ctx, pgUserID); txErr != nil {
			return txErr
		}
		return q.RevokeUserRefreshTokens(ctx, userID)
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

	pgUserID := pgtype.UUID{Bytes: u.ID, Valid: true}
	return s.repo.WithinTx(ctx, func(q db.Querier) error {
		if txErr := q.DeleteUserVerificationTokensByPurpose(ctx, db.DeleteUserVerificationTokensByPurposeParams{
			UserID:  pgUserID,
			Purpose: tokenPurposePasswordReset,
		}); txErr != nil {
			return txErr
		}
		_, txErr := q.CreateVerificationToken(ctx, db.CreateVerificationTokenParams{
			ID:        uuid.New(),
			TokenHash: crypto.HashToken(token),
			Purpose:   tokenPurposePasswordReset,
			UserID:    pgUserID,
			ExpiresAt: pgtype.Timestamptz{Time: time.Now().Add(verificationTokenTTL), Valid: true},
		})
		return txErr
	})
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

	return s.repo.WithinTx(ctx, func(q db.Querier) error {
		vt, ok, txErr := s.lookupVerificationToken(ctx, q, token, tokenPurposePasswordReset)
		if txErr != nil {
			return txErr
		}
		if !ok || !vt.UserID.Valid {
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

		userID := uuid.UUID(vt.UserID.Bytes)
		if _, txErr := q.UpdateUserPassword(ctx, db.UpdateUserPasswordParams{
			ID:           userID,
			PasswordHash: pgtype.Text{String: string(passwordHash), Valid: true},
		}); txErr != nil {
			if errors.Is(txErr, pgx.ErrNoRows) {
				return ErrInvalidToken
			}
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
