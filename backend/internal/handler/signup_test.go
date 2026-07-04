package handler

import (
	"context"
	cryptorand "crypto/rand"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/travail/vellichor/backend/internal/api"
	"github.com/travail/vellichor/backend/internal/crypto"
	db "github.com/travail/vellichor/backend/internal/db/sqlc"
)

// newTestHandler builds a Handler backed by the Postgres instance pointed to
// by DATABASE_URL (the same database CI's backend-test job migrates and
// tests against). It skips the test if DATABASE_URL is not set.
func newTestHandler(t *testing.T) *Handler {
	t.Helper()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set, skipping integration test")
	}

	pool, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		t.Fatalf("pgxpool.New: %v", err)
	}
	t.Cleanup(pool.Close)

	cipher, err := crypto.NewEmailCipher(randomBytes(t, 32))
	if err != nil {
		t.Fatalf("NewEmailCipher: %v", err)
	}

	return New(pool, cipher, randomBytes(t, 32), 24*time.Hour)
}

func randomBytes(t *testing.T, n int) []byte {
	t.Helper()
	b := make([]byte, n)
	if _, err := cryptorand.Read(b); err != nil {
		t.Fatalf("read random bytes: %v", err)
	}
	return b
}

func uniqueEmail() string {
	return "test-" + uuid.New().String() + "@example.com"
}

func uniqueName() string {
	return "test-" + uuid.New().String()
}

// seedVerificationToken creates a verification token the same way SignUp
// does, and returns the plaintext token string. Handler does not expose the
// token it generates internally (by design, it is never sent back to the
// caller), so tests exercising VerifyEmail/CompleteSignUp seed one directly
// using the handler's own cipher and queries.
func seedVerificationToken(t *testing.T, h *Handler, email string, expiresAt time.Time) string {
	t.Helper()
	ctx := context.Background()

	token, err := h.emailCipher.Encrypt(email)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	_, err = h.queries.CreateVerificationToken(ctx, db.CreateVerificationTokenParams{
		ID:        uuid.New(),
		TokenHash: crypto.HashToken(token),
		ExpiresAt: pgtype.Timestamptz{Time: expiresAt, Valid: true},
	})
	if err != nil {
		t.Fatalf("CreateVerificationToken: %v", err)
	}
	return token
}

func cleanupUserByEmail(t *testing.T, h *Handler, email string) {
	t.Helper()
	t.Cleanup(func() {
		if _, err := h.pool.Exec(context.Background(), "DELETE FROM users WHERE email = $1", email); err != nil {
			t.Logf("cleanup user %s: %v", email, err)
		}
	})
}

func TestSignUp(t *testing.T) {
	h := newTestHandler(t)
	ctx := context.Background()

	t.Run("new email creates a verification token", func(t *testing.T) {
		email := uniqueEmail()

		var before int
		if err := h.pool.QueryRow(ctx, "SELECT COUNT(*) FROM verification_tokens").Scan(&before); err != nil {
			t.Fatalf("count before: %v", err)
		}

		res, err := h.SignUp(ctx, &api.SignUpInput{Email: email})
		if err != nil {
			t.Fatalf("SignUp: %v", err)
		}
		if _, ok := res.(*api.SignUpNoContent); !ok {
			t.Fatalf("SignUp result = %#v, want *api.SignUpNoContent", res)
		}

		var after int
		if err := h.pool.QueryRow(ctx, "SELECT COUNT(*) FROM verification_tokens").Scan(&after); err != nil {
			t.Fatalf("count after: %v", err)
		}
		if after != before+1 {
			t.Errorf("verification_tokens count = %d, want %d", after, before+1)
		}
	})

	t.Run("email already registered is rejected", func(t *testing.T) {
		email := uniqueEmail()
		cleanupUserByEmail(t, h, email)
		if _, err := h.queries.CreateUser(ctx, db.CreateUserParams{
			ID:           uuid.New(),
			Name:         uniqueName(),
			Email:        email,
			PasswordHash: pgtype.Text{String: "hash", Valid: true},
		}); err != nil {
			t.Fatalf("seed CreateUser: %v", err)
		}

		res, err := h.SignUp(ctx, &api.SignUpInput{Email: email})
		if err != nil {
			t.Fatalf("SignUp: %v", err)
		}
		if _, ok := res.(*api.SignUpConflict); !ok {
			t.Fatalf("SignUp result = %#v, want *api.SignUpConflict", res)
		}
	})
}

func TestVerifyEmail(t *testing.T) {
	h := newTestHandler(t)
	ctx := context.Background()

	t.Run("valid token returns the embedded email", func(t *testing.T) {
		email := uniqueEmail()
		token := seedVerificationToken(t, h, email, time.Now().Add(time.Hour))

		res, err := h.VerifyEmail(ctx, api.VerifyEmailParams{Token: token})
		if err != nil {
			t.Fatalf("VerifyEmail: %v", err)
		}
		result, ok := res.(*api.VerifyEmailResult)
		if !ok {
			t.Fatalf("VerifyEmail result = %#v, want *api.VerifyEmailResult", res)
		}
		if result.Email != email {
			t.Errorf("Email = %q, want %q", result.Email, email)
		}
	})

	t.Run("unknown token is rejected", func(t *testing.T) {
		res, err := h.VerifyEmail(ctx, api.VerifyEmailParams{Token: "not-a-real-token"})
		if err != nil {
			t.Fatalf("VerifyEmail: %v", err)
		}
		if _, ok := res.(*api.Error); !ok {
			t.Fatalf("VerifyEmail result = %#v, want *api.Error", res)
		}
	})

	t.Run("expired token is rejected", func(t *testing.T) {
		email := uniqueEmail()
		token := seedVerificationToken(t, h, email, time.Now().Add(-time.Minute))

		res, err := h.VerifyEmail(ctx, api.VerifyEmailParams{Token: token})
		if err != nil {
			t.Fatalf("VerifyEmail: %v", err)
		}
		if _, ok := res.(*api.Error); !ok {
			t.Fatalf("VerifyEmail result = %#v, want *api.Error", res)
		}
	})
}

func TestCompleteSignUp(t *testing.T) {
	h := newTestHandler(t)
	ctx := context.Background()

	t.Run("valid token creates a user and issues a JWT", func(t *testing.T) {
		email := uniqueEmail()
		name := uniqueName()
		token := seedVerificationToken(t, h, email, time.Now().Add(time.Hour))
		cleanupUserByEmail(t, h, email)

		res, err := h.CompleteSignUp(ctx, &api.CompleteSignUpInput{
			Token:    token,
			Name:     name,
			Password: "correct horse battery staple",
		})
		if err != nil {
			t.Fatalf("CompleteSignUp: %v", err)
		}
		authToken, ok := res.(*api.AuthToken)
		if !ok {
			t.Fatalf("CompleteSignUp result = %#v, want *api.AuthToken", res)
		}

		user, err := h.queries.GetUserByEmail(ctx, email)
		if err != nil {
			t.Fatalf("GetUserByEmail: %v", err)
		}
		if user.Name != name {
			t.Errorf("created user name = %q, want %q", user.Name, name)
		}

		claims := &jwt.RegisteredClaims{}
		parsed, err := jwt.ParseWithClaims(authToken.Token, claims, func(*jwt.Token) (any, error) {
			return h.jwtSecret, nil
		})
		if err != nil || !parsed.Valid {
			t.Fatalf("parse issued JWT: %v", err)
		}
		if claims.Subject != user.ID.String() {
			t.Errorf("JWT subject = %q, want %q", claims.Subject, user.ID.String())
		}

		if _, err := h.queries.GetVerificationTokenByHash(ctx, crypto.HashToken(token)); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("verification token should have been deleted, got err=%v", err)
		}
	})

	t.Run("unknown token is rejected", func(t *testing.T) {
		res, err := h.CompleteSignUp(ctx, &api.CompleteSignUpInput{
			Token:    "not-a-real-token",
			Name:     uniqueName(),
			Password: "correct horse battery staple",
		})
		if err != nil {
			t.Fatalf("CompleteSignUp: %v", err)
		}
		if _, ok := res.(*api.CompleteSignUpBadRequest); !ok {
			t.Fatalf("CompleteSignUp result = %#v, want *api.CompleteSignUpBadRequest", res)
		}
	})

	t.Run("expired token is rejected", func(t *testing.T) {
		email := uniqueEmail()
		token := seedVerificationToken(t, h, email, time.Now().Add(-time.Minute))

		res, err := h.CompleteSignUp(ctx, &api.CompleteSignUpInput{
			Token:    token,
			Name:     uniqueName(),
			Password: "correct horse battery staple",
		})
		if err != nil {
			t.Fatalf("CompleteSignUp: %v", err)
		}
		if _, ok := res.(*api.CompleteSignUpBadRequest); !ok {
			t.Fatalf("CompleteSignUp result = %#v, want *api.CompleteSignUpBadRequest", res)
		}
	})

	t.Run("email already registered is rejected", func(t *testing.T) {
		existingEmail := uniqueEmail()
		cleanupUserByEmail(t, h, existingEmail)
		if _, err := h.queries.CreateUser(ctx, db.CreateUserParams{
			ID:           uuid.New(),
			Name:         uniqueName(),
			Email:        existingEmail,
			PasswordHash: pgtype.Text{String: "hash", Valid: true},
		}); err != nil {
			t.Fatalf("seed CreateUser: %v", err)
		}

		token := seedVerificationToken(t, h, existingEmail, time.Now().Add(time.Hour))
		res, err := h.CompleteSignUp(ctx, &api.CompleteSignUpInput{
			Token:    token,
			Name:     uniqueName(),
			Password: "correct horse battery staple",
		})
		if err != nil {
			t.Fatalf("CompleteSignUp: %v", err)
		}
		if _, ok := res.(*api.CompleteSignUpConflict); !ok {
			t.Fatalf("CompleteSignUp result = %#v, want *api.CompleteSignUpConflict", res)
		}
	})

	t.Run("name already registered is rejected", func(t *testing.T) {
		existingName := uniqueName()
		existingEmail := uniqueEmail()
		cleanupUserByEmail(t, h, existingEmail)
		if _, err := h.queries.CreateUser(ctx, db.CreateUserParams{
			ID:           uuid.New(),
			Name:         existingName,
			Email:        existingEmail,
			PasswordHash: pgtype.Text{String: "hash", Valid: true},
		}); err != nil {
			t.Fatalf("seed CreateUser: %v", err)
		}

		newEmail := uniqueEmail()
		token := seedVerificationToken(t, h, newEmail, time.Now().Add(time.Hour))
		res, err := h.CompleteSignUp(ctx, &api.CompleteSignUpInput{
			Token:    token,
			Name:     existingName,
			Password: "correct horse battery staple",
		})
		if err != nil {
			t.Fatalf("CompleteSignUp: %v", err)
		}
		if _, ok := res.(*api.CompleteSignUpConflict); !ok {
			t.Fatalf("CompleteSignUp result = %#v, want *api.CompleteSignUpConflict", res)
		}
	})
}
