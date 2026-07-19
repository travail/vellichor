package auth

import (
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

func randomSecret(t *testing.T) []byte {
	t.Helper()
	return []byte("test-secret-" + uuid.NewString())
}

func TestTokenServiceIssueParse(t *testing.T) {
	t.Run("issue then parse returns the original user ID", func(t *testing.T) {
		svc := NewTokenService(randomSecret(t), time.Hour)
		userID := uuid.New()

		token, err := svc.Issue(userID)
		if err != nil {
			t.Fatalf("Issue: %v", err)
		}

		gotUserID, err := svc.Parse(token)
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		if gotUserID != userID {
			t.Errorf("Parse userID = %q, want %q", gotUserID, userID)
		}
	})

	t.Run("expired token is rejected", func(t *testing.T) {
		svc := NewTokenService(randomSecret(t), -time.Hour)
		token, err := svc.Issue(uuid.New())
		if err != nil {
			t.Fatalf("Issue: %v", err)
		}

		if _, err := svc.Parse(token); err == nil {
			t.Fatal("Parse of expired token succeeded, want error")
		}
	})

	t.Run("malformed token is rejected", func(t *testing.T) {
		svc := NewTokenService(randomSecret(t), time.Hour)

		if _, err := svc.Parse("not-a-jwt"); err == nil {
			t.Fatal("Parse of malformed token succeeded, want error")
		}
	})

	t.Run("token signed with a different secret is rejected", func(t *testing.T) {
		issuer := NewTokenService(randomSecret(t), time.Hour)
		verifier := NewTokenService(randomSecret(t), time.Hour)

		token, err := issuer.Issue(uuid.New())
		if err != nil {
			t.Fatalf("Issue: %v", err)
		}

		if _, err := verifier.Parse(token); err == nil {
			t.Fatal("Parse with wrong secret succeeded, want error")
		}
	})

	t.Run("token signed with a different algorithm is rejected", func(t *testing.T) {
		secret := randomSecret(t)
		svc := NewTokenService(secret, time.Hour)

		now := time.Now()
		claims := jwt.RegisteredClaims{
			Subject:   uuid.New().String(),
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(time.Hour)),
		}
		token, err := jwt.NewWithClaims(jwt.SigningMethodHS512, claims).SignedString(secret)
		if err != nil {
			t.Fatalf("sign with HS512: %v", err)
		}

		if _, err := svc.Parse(token); err == nil {
			t.Fatal("Parse of HS512 token succeeded, want error (only HS256 should be accepted)")
		}
	})
}
