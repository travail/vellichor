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
	t.Run("issue then parse returns the original user ID and token version", func(t *testing.T) {
		svc := NewTokenService(randomSecret(t), time.Hour)
		userID := uuid.New()
		const wantVer int32 = 3

		token, err := svc.Issue(userID, wantVer)
		if err != nil {
			t.Fatalf("Issue: %v", err)
		}

		got, err := svc.Parse(token)
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		if got.UserID != userID {
			t.Errorf("Parse UserID = %q, want %q", got.UserID, userID)
		}
		if got.TokenVersion != wantVer {
			t.Errorf("Parse TokenVersion = %d, want %d", got.TokenVersion, wantVer)
		}
	})

	t.Run("non-positive token version is rejected on issue", func(t *testing.T) {
		svc := NewTokenService(randomSecret(t), time.Hour)
		if _, err := svc.Issue(uuid.New(), 0); err == nil {
			t.Fatal("Issue with version 0 succeeded, want error")
		}
		if _, err := svc.Issue(uuid.New(), -1); err == nil {
			t.Fatal("Issue with version -1 succeeded, want error")
		}
	})

	t.Run("expired token is rejected", func(t *testing.T) {
		svc := NewTokenService(randomSecret(t), -time.Hour)
		token, err := svc.Issue(uuid.New(), 1)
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

		token, err := issuer.Issue(uuid.New(), 1)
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
		claims := accessClaims{
			RegisteredClaims: jwt.RegisteredClaims{
				Issuer:    DefaultIssuer,
				Audience:  jwt.ClaimStrings{DefaultAudience},
				Subject:   uuid.New().String(),
				IssuedAt:  jwt.NewNumericDate(now),
				ExpiresAt: jwt.NewNumericDate(now.Add(time.Hour)),
			},
			TokenVersion: 1,
		}
		tok := jwt.NewWithClaims(jwt.SigningMethodHS512, claims)
		tok.Header["kid"] = DefaultKeyID
		token, err := tok.SignedString(secret)
		if err != nil {
			t.Fatalf("sign with HS512: %v", err)
		}

		if _, err := svc.Parse(token); err == nil {
			t.Fatal("Parse of HS512 token succeeded, want error (only HS256 should be accepted)")
		}
	})

	t.Run("missing or unknown kid is rejected", func(t *testing.T) {
		secret := randomSecret(t)
		svc := NewTokenService(secret, time.Hour, WithKeyID("k1"))
		now := time.Now()
		claims := accessClaims{
			RegisteredClaims: jwt.RegisteredClaims{
				Issuer:    DefaultIssuer,
				Audience:  jwt.ClaimStrings{DefaultAudience},
				Subject:   uuid.New().String(),
				IssuedAt:  jwt.NewNumericDate(now),
				ExpiresAt: jwt.NewNumericDate(now.Add(time.Hour)),
			},
			TokenVersion: 1,
		}

		noKID, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(secret)
		if err != nil {
			t.Fatalf("sign without kid: %v", err)
		}
		if _, err := svc.Parse(noKID); err == nil {
			t.Fatal("Parse without kid succeeded, want error")
		}

		unknownTok := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
		unknownTok.Header["kid"] = "unknown"
		unknownKID, err := unknownTok.SignedString(secret)
		if err != nil {
			t.Fatalf("sign with unknown kid: %v", err)
		}
		if _, err := svc.Parse(unknownKID); err == nil {
			t.Fatal("Parse with unknown kid succeeded, want error")
		}
	})

	t.Run("wrong iss or aud is rejected", func(t *testing.T) {
		secret := randomSecret(t)
		verifier := NewTokenService(secret, time.Hour)
		wrongIss := NewTokenService(secret, time.Hour, WithIssuer("other"))
		wrongAud := NewTokenService(secret, time.Hour, WithAudience("other"))

		tokIss, err := wrongIss.Issue(uuid.New(), 1)
		if err != nil {
			t.Fatalf("Issue wrong iss: %v", err)
		}
		if _, err := verifier.Parse(tokIss); err == nil {
			t.Fatal("Parse with wrong iss succeeded, want error")
		}

		tokAud, err := wrongAud.Issue(uuid.New(), 1)
		if err != nil {
			t.Fatalf("Issue wrong aud: %v", err)
		}
		if _, err := verifier.Parse(tokAud); err == nil {
			t.Fatal("Parse with wrong aud succeeded, want error")
		}
	})

	t.Run("missing or zero ver claim is rejected", func(t *testing.T) {
		secret := randomSecret(t)
		svc := NewTokenService(secret, time.Hour)
		now := time.Now()
		claims := jwt.RegisteredClaims{
			Issuer:    DefaultIssuer,
			Audience:  jwt.ClaimStrings{DefaultAudience},
			Subject:   uuid.New().String(),
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(time.Hour)),
		}
		tok := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
		tok.Header["kid"] = DefaultKeyID
		signed, err := tok.SignedString(secret)
		if err != nil {
			t.Fatalf("sign without ver: %v", err)
		}
		if _, err := svc.Parse(signed); err == nil {
			t.Fatal("Parse without ver claim succeeded, want error")
		}
	})

	t.Run("key rotation accepts previous key and signs with active key", func(t *testing.T) {
		oldSecret := randomSecret(t)
		newSecret := randomSecret(t)
		userID := uuid.New()

		oldIssuer := NewTokenService(oldSecret, time.Hour, WithKeyID("k1"))
		oldToken, err := oldIssuer.Issue(userID, 2)
		if err != nil {
			t.Fatalf("old Issue: %v", err)
		}

		prev := map[string][]byte{"k1": oldSecret}
		rotated := NewTokenService(newSecret, time.Hour, WithKeyID("k2"), WithPreviousKeys(prev))
		// Mutate caller's map/slice to confirm defensive copy.
		oldSecret[0] ^= 0xff
		delete(prev, "k1")

		gotOld, err := rotated.Parse(oldToken)
		if err != nil {
			t.Fatalf("rotated Parse(oldToken): %v", err)
		}
		if gotOld.UserID != userID || gotOld.TokenVersion != 2 {
			t.Errorf("rotated Parse(oldToken) = %+v, want user=%s ver=2", gotOld, userID)
		}

		newToken, err := rotated.Issue(userID, 3)
		if err != nil {
			t.Fatalf("rotated Issue: %v", err)
		}
		if _, err := oldIssuer.Parse(newToken); err == nil {
			t.Fatal("oldIssuer unexpectedly verified token signed with active key k2")
		}
		gotNew, err := rotated.Parse(newToken)
		if err != nil {
			t.Fatalf("rotated Parse(newToken): %v", err)
		}
		if gotNew.UserID != userID || gotNew.TokenVersion != 3 {
			t.Errorf("rotated Parse(newToken) = %+v, want user=%s ver=3", gotNew, userID)
		}
	})

	t.Run("IssueSession embeds and parses sid claim", func(t *testing.T) {
		svc := NewTokenService(randomSecret(t), time.Hour)
		userID := uuid.New()
		sessionID := uuid.New()

		if _, err := svc.IssueSession(userID, 1, uuid.Nil); err == nil {
			t.Fatal("IssueSession(uuid.Nil) unexpectedly succeeded")
		}

		token, err := svc.IssueSession(userID, 2, sessionID)
		if err != nil {
			t.Fatalf("IssueSession: %v", err)
		}
		claims, err := svc.Parse(token)
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		if claims.UserID != userID || claims.TokenVersion != 2 || claims.SessionID != sessionID {
			t.Errorf("Parse = %+v, want user=%s ver=2 sid=%s", claims, userID, sessionID)
		}
	})
}
