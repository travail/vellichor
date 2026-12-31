package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"golang.org/x/crypto/bcrypt"

	"github.com/travail/vellichor/backend/internal/auth"
	"github.com/travail/vellichor/backend/internal/crypto"
	db "github.com/travail/vellichor/backend/internal/db/sqlc"
)

func TestConfirmPasswordResetRollsBackWhenTokenAlreadyConsumed(t *testing.T) {
	userID := uuid.New()
	repo := &fakeAuthRepo{
		getVerificationTokenFn: func(ctx context.Context, hash string) (db.VerificationToken, error) {
			return db.VerificationToken{
				ID:        uuid.New(),
				TokenHash: hash,
				Purpose:   tokenPurposePasswordReset,
				UserID:    pgtype.UUID{Bytes: userID, Valid: true},
				ExpiresAt: pgtype.Timestamptz{Time: time.Now().Add(time.Hour), Valid: true},
			}, nil
		},
		deleteVerificationFn: func(ctx context.Context, id uuid.UUID) (int64, error) {
			return 0, nil
		},
	}

	svc := NewAuthService(repo, newTestEmailCipher(t), auth.NewTokenService([]byte("test-secret-0123456789abcdef0123"), time.Minute), time.Hour)
	err := svc.ConfirmPasswordReset(context.Background(), "reset-token", "new-valid-password-123")
	if !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("err = %v, want ErrInvalidToken", err)
	}
	if repo.txRollbacks != 1 || repo.txCommits != 0 {
		t.Errorf("tx rollbacks=%d commits=%d, want 1 and 0", repo.txRollbacks, repo.txCommits)
	}
}

func TestConfirmEmailChangeRollsBackWhenTokenAlreadyConsumed(t *testing.T) {
	cipher := newTestEmailCipher(t)
	token, err := cipher.Encrypt("new@example.com", crypto.PurposeEmailChange)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	userID := uuid.New()
	repo := &fakeAuthRepo{
		getVerificationTokenFn: func(ctx context.Context, hash string) (db.VerificationToken, error) {
			return db.VerificationToken{
				ID:        uuid.New(),
				TokenHash: hash,
				Purpose:   tokenPurposeEmailChange,
				UserID:    pgtype.UUID{Bytes: userID, Valid: true},
				ExpiresAt: pgtype.Timestamptz{Time: time.Now().Add(time.Hour), Valid: true},
			}, nil
		},
		deleteVerificationFn: func(ctx context.Context, id uuid.UUID) (int64, error) {
			return 0, nil
		},
	}

	svc := NewAuthService(repo, cipher, auth.NewTokenService([]byte("test-secret-0123456789abcdef0123"), time.Minute), time.Hour)
	err = svc.ConfirmEmailChange(context.Background(), userID, token)
	if !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("err = %v, want ErrInvalidToken", err)
	}
	if repo.txRollbacks != 1 || repo.txCommits != 0 {
		t.Errorf("tx rollbacks=%d commits=%d, want 1 and 0", repo.txRollbacks, repo.txCommits)
	}
}

func TestConfirmPasswordResetRejectsWrongPurpose(t *testing.T) {
	userID := uuid.New()
	repo := &fakeAuthRepo{
		getVerificationTokenFn: func(ctx context.Context, hash string) (db.VerificationToken, error) {
			return db.VerificationToken{
				ID:        uuid.New(),
				TokenHash: hash,
				Purpose:   tokenPurposeEmailChange,
				UserID:    pgtype.UUID{Bytes: userID, Valid: true},
				ExpiresAt: pgtype.Timestamptz{Time: time.Now().Add(time.Hour), Valid: true},
			}, nil
		},
	}

	svc := NewAuthService(repo, newTestEmailCipher(t), auth.NewTokenService([]byte("test-secret-0123456789abcdef0123"), time.Minute), time.Hour)
	err := svc.ConfirmPasswordReset(context.Background(), "wrong-purpose", "new-valid-password-123")
	if !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("err = %v, want ErrInvalidToken", err)
	}
}

func TestDeleteAccountPasswordAndConfirmNameChecks(t *testing.T) {
	pwHash, err := bcrypt.GenerateFromPassword([]byte("correct-password-123"), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("GenerateFromPassword: %v", err)
	}
	pwUserID := uuid.New()
	googleUserID := uuid.New()

	repo := &fakeAuthRepo{
		getUserByIDFn: func(ctx context.Context, id uuid.UUID) (db.User, error) {
			switch id {
			case pwUserID:
				return db.User{ID: pwUserID, Name: "alice", PasswordHash: pgtype.Text{String: string(pwHash), Valid: true}}, nil
			case googleUserID:
				return db.User{ID: googleUserID, Name: "bob", GoogleSub: pgtype.Text{String: "sub-bob", Valid: true}}, nil
			default:
				return db.User{}, pgx.ErrNoRows
			}
		},
	}

	svc := NewAuthService(repo, newTestEmailCipher(t), auth.NewTokenService([]byte("test-secret-0123456789abcdef0123"), time.Minute), time.Hour)

	if err := svc.DeleteAccount(context.Background(), pwUserID, "wrong", ""); !errors.Is(err, ErrInvalidPassword) {
		t.Errorf("wrong password err = %v, want ErrInvalidPassword", err)
	}
	if err := svc.DeleteAccount(context.Background(), googleUserID, "", "not-bob"); !errors.Is(err, ErrInvalidInput) {
		t.Errorf("wrong confirmName err = %v, want ErrInvalidInput", err)
	}
}
