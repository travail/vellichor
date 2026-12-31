package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"golang.org/x/crypto/bcrypt"

	"github.com/travail/vellichor/backend/internal/auth"
	"github.com/travail/vellichor/backend/internal/crypto"
	db "github.com/travail/vellichor/backend/internal/db/sqlc"
	"github.com/travail/vellichor/backend/internal/googleauth"
)

type fakeAuthRepo struct {
	db.Querier

	txCommits   int
	txRollbacks int

	getVerificationTokenFn    func(ctx context.Context, hash string) (db.VerificationToken, error)
	deleteVerificationFn      func(ctx context.Context, id uuid.UUID) (int64, error)
	deleteSignupByEmailHashFn func(ctx context.Context, emailHash pgtype.Text) error
	createVerificationTokenFn func(ctx context.Context, arg db.CreateVerificationTokenParams) (db.VerificationToken, error)
	incrementTokenVersionFn   func(ctx context.Context, id uuid.UUID) error
	getUserByEmailFn          func(ctx context.Context, email string) (db.User, error)
	getUserByNameFn           func(ctx context.Context, name string) (db.User, error)
	getUserByIDFn             func(ctx context.Context, id uuid.UUID) (db.User, error)
	getUserByGoogleSubFn      func(ctx context.Context, googleSub pgtype.Text) (db.User, error)
	linkGoogleSubFn           func(ctx context.Context, arg db.LinkGoogleSubParams) (db.User, error)
	createUserFn              func(ctx context.Context, arg db.CreateUserParams) (db.User, error)
	createRefreshFn           func(ctx context.Context, arg db.CreateRefreshTokenParams) (db.RefreshToken, error)
	getRefreshForUpdateFn     func(ctx context.Context, hash string) (db.RefreshToken, error)
	consumeRefreshFn          func(ctx context.Context, id uuid.UUID) (int64, error)
	revokeFamilyFn            func(ctx context.Context, familyID uuid.UUID) error
}

func (f *fakeAuthRepo) WithinTx(ctx context.Context, fn func(q db.Querier) error) error {
	if err := fn(f); err != nil {
		f.txRollbacks++
		return err
	}
	f.txCommits++
	return nil
}

func (f *fakeAuthRepo) GetVerificationTokenByHash(ctx context.Context, hash string) (db.VerificationToken, error) {
	if f.getVerificationTokenFn != nil {
		return f.getVerificationTokenFn(ctx, hash)
	}
	return db.VerificationToken{}, pgx.ErrNoRows
}

func (f *fakeAuthRepo) DeleteVerificationToken(ctx context.Context, id uuid.UUID) (int64, error) {
	if f.deleteVerificationFn != nil {
		return f.deleteVerificationFn(ctx, id)
	}
	return 1, nil
}

func (f *fakeAuthRepo) DeleteSignupVerificationTokensByEmailHash(ctx context.Context, emailHash pgtype.Text) error {
	if f.deleteSignupByEmailHashFn != nil {
		return f.deleteSignupByEmailHashFn(ctx, emailHash)
	}
	return nil
}

func (f *fakeAuthRepo) CreateVerificationToken(ctx context.Context, arg db.CreateVerificationTokenParams) (db.VerificationToken, error) {
	if f.createVerificationTokenFn != nil {
		return f.createVerificationTokenFn(ctx, arg)
	}
	return db.VerificationToken{ID: arg.ID, TokenHash: arg.TokenHash, Purpose: arg.Purpose, EmailHash: arg.EmailHash}, nil
}

func (f *fakeAuthRepo) IncrementUserTokenVersion(ctx context.Context, id uuid.UUID) error {
	if f.incrementTokenVersionFn != nil {
		return f.incrementTokenVersionFn(ctx, id)
	}
	return nil
}

func (f *fakeAuthRepo) GetUserByEmail(ctx context.Context, email string) (db.User, error) {
	if f.getUserByEmailFn != nil {
		return f.getUserByEmailFn(ctx, email)
	}
	return db.User{}, pgx.ErrNoRows
}

func (f *fakeAuthRepo) GetUserByName(ctx context.Context, name string) (db.User, error) {
	if f.getUserByNameFn != nil {
		return f.getUserByNameFn(ctx, name)
	}
	return db.User{}, pgx.ErrNoRows
}

func (f *fakeAuthRepo) GetUserByID(ctx context.Context, id uuid.UUID) (db.User, error) {
	if f.getUserByIDFn != nil {
		return f.getUserByIDFn(ctx, id)
	}
	return db.User{}, pgx.ErrNoRows
}

func (f *fakeAuthRepo) GetUserByGoogleSub(ctx context.Context, googleSub pgtype.Text) (db.User, error) {
	if f.getUserByGoogleSubFn != nil {
		return f.getUserByGoogleSubFn(ctx, googleSub)
	}
	return db.User{}, pgx.ErrNoRows
}

func (f *fakeAuthRepo) LinkGoogleSub(ctx context.Context, arg db.LinkGoogleSubParams) (db.User, error) {
	if f.linkGoogleSubFn != nil {
		return f.linkGoogleSubFn(ctx, arg)
	}
	return db.User{ID: arg.ID, GoogleSub: arg.GoogleSub}, nil
}

func (f *fakeAuthRepo) CreateUser(ctx context.Context, arg db.CreateUserParams) (db.User, error) {
	if f.createUserFn != nil {
		return f.createUserFn(ctx, arg)
	}
	return db.User{ID: arg.ID, Name: arg.Name, Email: arg.Email}, nil
}

func (f *fakeAuthRepo) CreateRefreshToken(ctx context.Context, arg db.CreateRefreshTokenParams) (db.RefreshToken, error) {
	if f.createRefreshFn != nil {
		return f.createRefreshFn(ctx, arg)
	}
	return db.RefreshToken{ID: arg.ID, FamilyID: arg.FamilyID, UserID: arg.UserID}, nil
}

func (f *fakeAuthRepo) GetRefreshTokenByHashForUpdate(ctx context.Context, hash string) (db.RefreshToken, error) {
	if f.getRefreshForUpdateFn != nil {
		return f.getRefreshForUpdateFn(ctx, hash)
	}
	return db.RefreshToken{}, pgx.ErrNoRows
}

func (f *fakeAuthRepo) ConsumeRefreshToken(ctx context.Context, id uuid.UUID) (int64, error) {
	if f.consumeRefreshFn != nil {
		return f.consumeRefreshFn(ctx, id)
	}
	return 1, nil
}

func (f *fakeAuthRepo) RevokeRefreshTokenFamily(ctx context.Context, familyID uuid.UUID) error {
	if f.revokeFamilyFn != nil {
		return f.revokeFamilyFn(ctx, familyID)
	}
	return nil
}

func newTestEmailCipher(t *testing.T) *crypto.EmailCipher {
	t.Helper()
	key := make([]byte, 32)
	c, err := crypto.NewEmailCipher(key)
	if err != nil {
		t.Fatalf("NewEmailCipher: %v", err)
	}
	return c
}

func TestCompleteSignUpRollsBackWhenTokenAlreadyConsumed(t *testing.T) {
	cipher := newTestEmailCipher(t)
	token, err := cipher.Encrypt("alice@example.com", crypto.PurposeSignup)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	repo := &fakeAuthRepo{
		getVerificationTokenFn: func(ctx context.Context, hash string) (db.VerificationToken, error) {
			return db.VerificationToken{
				ID:        uuid.New(),
				TokenHash: hash,
				Purpose:   tokenPurposeSignup,
				ExpiresAt: pgtype.Timestamptz{Time: time.Now().Add(time.Hour), Valid: true},
			}, nil
		},
		deleteVerificationFn: func(ctx context.Context, id uuid.UUID) (int64, error) {
			return 0, nil
		},
	}

	svc := NewAuthService(repo, cipher, auth.NewTokenService([]byte("test-secret-0123456789abcdef0123"), time.Minute), time.Hour)
	_, err = svc.CompleteSignUp(context.Background(), token, "alice", "valid-password-123")
	if !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("err = %v, want ErrInvalidToken", err)
	}
	if repo.txRollbacks != 1 || repo.txCommits != 0 {
		t.Errorf("tx rollbacks=%d commits=%d, want 1 and 0", repo.txRollbacks, repo.txCommits)
	}
}

func TestRefreshSessionReusedTokenCommitsRevocationAndClearsCookies(t *testing.T) {
	familyID := uuid.New()
	revoked := false
	repo := &fakeAuthRepo{
		getRefreshForUpdateFn: func(ctx context.Context, hash string) (db.RefreshToken, error) {
			return db.RefreshToken{
				ID:         uuid.New(),
				FamilyID:   familyID,
				UserID:     uuid.New(),
				ConsumedAt: pgtype.Timestamptz{Time: time.Now().Add(-time.Minute), Valid: true},
				ExpiresAt:  pgtype.Timestamptz{Time: time.Now().Add(time.Hour), Valid: true},
			}, nil
		},
		revokeFamilyFn: func(ctx context.Context, got uuid.UUID) error {
			revoked = (got == familyID)
			return nil
		},
	}
	svc := NewAuthService(repo, newTestEmailCipher(t), auth.NewTokenService([]byte("test-secret-0123456789abcdef0123"), time.Minute), time.Hour)
	res, err := svc.RefreshSession(context.Background(), "reused-token")
	if err != nil {
		t.Fatalf("RefreshSession: %v", err)
	}
	if res.Outcome != RefreshUnauthorizedClear {
		t.Errorf("outcome = %v, want RefreshUnauthorizedClear", res.Outcome)
	}
	if !revoked || repo.txCommits != 1 || repo.txRollbacks != 0 {
		t.Errorf("revoked=%v commits=%d rollbacks=%d, want true, 1, 0", revoked, repo.txCommits, repo.txRollbacks)
	}
}

func TestRefreshSessionMissingUserCommitsRevocationAndClearsCookies(t *testing.T) {
	familyID := uuid.New()
	revoked := false
	repo := &fakeAuthRepo{
		getRefreshForUpdateFn: func(ctx context.Context, hash string) (db.RefreshToken, error) {
			return db.RefreshToken{
				ID:        uuid.New(),
				FamilyID:  familyID,
				UserID:    uuid.New(),
				ExpiresAt: pgtype.Timestamptz{Time: time.Now().Add(time.Hour), Valid: true},
			}, nil
		},
		consumeRefreshFn: func(ctx context.Context, id uuid.UUID) (int64, error) { return 1, nil },
		getUserByIDFn:    func(ctx context.Context, id uuid.UUID) (db.User, error) { return db.User{}, pgx.ErrNoRows },
		revokeFamilyFn: func(ctx context.Context, got uuid.UUID) error {
			revoked = (got == familyID)
			return nil
		},
	}
	svc := NewAuthService(repo, newTestEmailCipher(t), auth.NewTokenService([]byte("test-secret-0123456789abcdef0123"), time.Minute), time.Hour)
	res, err := svc.RefreshSession(context.Background(), "orphan-token")
	if err != nil {
		t.Fatalf("RefreshSession: %v", err)
	}
	if res.Outcome != RefreshUnauthorizedClear {
		t.Errorf("outcome = %v, want RefreshUnauthorizedClear", res.Outcome)
	}
	if !revoked || repo.txCommits != 1 || repo.txRollbacks != 0 {
		t.Errorf("revoked=%v commits=%d rollbacks=%d, want true, 1, 0", revoked, repo.txCommits, repo.txRollbacks)
	}
}

func TestRefreshSessionLostRaceKeepsCookies(t *testing.T) {
	repo := &fakeAuthRepo{
		getRefreshForUpdateFn: func(ctx context.Context, hash string) (db.RefreshToken, error) {
			return db.RefreshToken{
				ID:        uuid.New(),
				FamilyID:  uuid.New(),
				UserID:    uuid.New(),
				ExpiresAt: pgtype.Timestamptz{Time: time.Now().Add(time.Hour), Valid: true},
			}, nil
		},
		consumeRefreshFn: func(ctx context.Context, id uuid.UUID) (int64, error) { return 0, nil },
	}
	svc := NewAuthService(repo, newTestEmailCipher(t), auth.NewTokenService([]byte("test-secret-0123456789abcdef0123"), time.Minute), time.Hour)
	res, err := svc.RefreshSession(context.Background(), "raced-token")
	if err != nil {
		t.Fatalf("RefreshSession: %v", err)
	}
	if res.Outcome != RefreshUnauthorizedKeep {
		t.Errorf("outcome = %v, want RefreshUnauthorizedKeep", res.Outcome)
	}
}

func TestGoogleBaseName(t *testing.T) {
	tests := []struct {
		name string
		p    googleauth.Profile
		want string
	}{
		{"display name is normalized", googleauth.Profile{Name: "  Alice Smith  ", Email: "a@example.com"}, "alice-smith"},
		{"a valid name is kept", googleauth.Profile{Name: "alice_01", Email: "a@example.com"}, "alice_01"},
		{"falls back to the email local part when the name is blank", googleauth.Profile{Name: " ", Email: "bob@example.com"}, "bob"},
		{"falls back to the email local part when nothing of the name is usable", googleauth.Profile{Name: "山田太郎", Email: "Taro.Yamada@example.com"}, "taro-yamada"},
		{"falls back to the email local part when the name is too short", googleauth.Profile{Name: "Al", Email: "alice@example.com"}, "alice"},
		{"falls back to the email local part when the name is reserved", googleauth.Profile{Name: "Admin", Email: "carol@example.com"}, "carol"},
		{"a long name is cut to 30 characters", googleauth.Profile{Name: strings.Repeat("a", 60)}, strings.Repeat("a", 30)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := googleBaseName(tt.p); got != tt.want {
				t.Errorf("googleBaseName() = %q, want %q", got, tt.want)
			}
		})
	}

	for name, p := range map[string]googleauth.Profile{
		"nothing usable at all":   {Name: "山田", Email: "山田@example.com"},
		"empty profile":           {},
		"reserved email name":     {Name: "", Email: "root@example.com"},
		"too short email name":    {Name: "", Email: "ab@example.com"},
		"email without a name":    {Name: "", Email: "@example.com"},
		"only symbols everywhere": {Name: "!!!", Email: "---@example.com"},
	} {
		t.Run("generated: "+name, func(t *testing.T) {
			got := googleBaseName(p)
			if !strings.HasPrefix(got, "user-") || len(got) != len("user-")+generatedNameRandomLength {
				t.Errorf("googleBaseName() = %q, want user- plus %d random characters", got, generatedNameRandomLength)
			}
			if err := ValidateUsername(got); err != nil {
				t.Errorf("googleBaseName() = %q is not a valid name: %v", got, err)
			}
		})
	}
}

func TestWithNameSuffix(t *testing.T) {
	bases := []string{
		"alice",
		strings.Repeat("x", 30),
		"a" + strings.Repeat("_", 24) + "bcd",
		"a" + strings.Repeat("-", 29),
		"abc",
	}
	for _, base := range bases {
		got := withNameSuffix(base)
		if err := ValidateUsername(got); err != nil {
			t.Errorf("withNameSuffix(%q) = %q is not a valid name: %v", base, got, err)
		}
		stem := trimNameEdges(truncateRunes(base, maxNameLength-1-nameSuffixLength))
		if !strings.HasPrefix(got, stem+"-") || len(got) != len(stem)+1+nameSuffixLength {
			t.Errorf("withNameSuffix(%q) = %q, want %q plus -xxxx", base, got, stem)
		}
	}

	if got := withNameSuffix("a" + strings.Repeat("_", 24) + "bcd"); len(got) != 6 {
		t.Errorf("withNameSuffix(a, 24 underscores, bcd) = %q, want 6 characters", got)
	}
}

func TestDummyPasswordHashCost(t *testing.T) {
	cost, err := bcrypt.Cost([]byte(dummyPasswordHash))
	if err != nil {
		t.Fatalf("dummyPasswordHash is not a valid bcrypt hash: %v", err)
	}
	if cost != bcrypt.DefaultCost {
		t.Fatalf("cost = %d, want bcrypt.DefaultCost (%d), the cost SignUp uses", cost, bcrypt.DefaultCost)
	}
}

func TestGoogleEmailNormalizationAndBlank(t *testing.T) {
	ctx := context.Background()

	t.Run("links case-insensitively to an existing password user", func(t *testing.T) {
		existingID := uuid.New()
		const existingEmail = "alice.test@example.com"
		var lookedUpEmail string
		var linkedSub string
		repo := &fakeAuthRepo{
			getUserByEmailFn: func(ctx context.Context, email string) (db.User, error) {
				lookedUpEmail = email
				if email == existingEmail {
					return db.User{ID: existingID, Email: existingEmail}, nil
				}
				return db.User{}, pgx.ErrNoRows
			},
			linkGoogleSubFn: func(ctx context.Context, arg db.LinkGoogleSubParams) (db.User, error) {
				linkedSub = arg.GoogleSub.String
				return db.User{ID: arg.ID, Email: existingEmail, GoogleSub: arg.GoogleSub}, nil
			},
		}
		svc := NewAuthService(repo, newTestEmailCipher(t), auth.NewTokenService([]byte("test-secret-0123456789abcdef0123"), time.Minute), time.Hour)

		user, outcome, err := svc.resolveGoogleUser(ctx, googleauth.Profile{
			Sub:           "sub-123",
			Email:         "  ALICE.TEST@EXAMPLE.COM ",
			EmailVerified: true,
			Name:          "Alice",
		})
		if err != nil {
			t.Fatalf("resolveGoogleUser: %v", err)
		}
		if lookedUpEmail != existingEmail {
			t.Errorf("lookedUpEmail = %q, want %q", lookedUpEmail, existingEmail)
		}
		if linkedSub != "sub-123" || outcome != googleResolved || user.ID != existingID {
			t.Errorf("outcome = %v, user.ID = %s, linkedSub = %q, want googleResolved, %s, %q", outcome, user.ID, linkedSub, existingID, "sub-123")
		}
	})

	t.Run("rejects whitespace-only email after trimming", func(t *testing.T) {
		repo := &fakeAuthRepo{}
		svc := NewAuthService(repo, newTestEmailCipher(t), auth.NewTokenService([]byte("test-secret-0123456789abcdef0123"), time.Minute), time.Hour)

		_, outcome, err := svc.resolveGoogleUser(ctx, googleauth.Profile{
			Sub:           "sub-blank",
			Email:         "   ",
			EmailVerified: true,
			Name:          "Blank",
		})
		if err != nil {
			t.Fatalf("resolveGoogleUser: %v", err)
		}
		if outcome != googleRejected {
			t.Errorf("outcome = %v, want googleRejected", outcome)
		}
	})
}

func TestSignUpReplacesPendingTokensByEmailHash(t *testing.T) {
	cipher := newTestEmailCipher(t)
	var deletedHashes []string
	var created []db.CreateVerificationTokenParams
	repo := &fakeAuthRepo{
		deleteSignupByEmailHashFn: func(_ context.Context, emailHash pgtype.Text) error {
			if emailHash.Valid {
				deletedHashes = append(deletedHashes, emailHash.String)
			}
			return nil
		},
		createVerificationTokenFn: func(_ context.Context, arg db.CreateVerificationTokenParams) (db.VerificationToken, error) {
			created = append(created, arg)
			return db.VerificationToken{ID: arg.ID}, nil
		},
	}
	svc := NewAuthService(repo, cipher, auth.NewTokenService([]byte("test-secret-0123456789abcdef0123"), time.Minute), time.Hour)

	if err := svc.SignUp(context.Background(), "Alice@Example.COM"); err != nil {
		t.Fatalf("SignUp: %v", err)
	}
	wantHash := cipher.HashEmail("alice@example.com")
	if len(deletedHashes) != 1 || deletedHashes[0] != wantHash {
		t.Errorf("deletedHashes = %v, want [%s]", deletedHashes, wantHash)
	}
	if len(created) != 1 || !created[0].EmailHash.Valid || created[0].EmailHash.String != wantHash {
		t.Errorf("created = %+v, want EmailHash=%s", created, wantHash)
	}
	if repo.txCommits != 1 || repo.txRollbacks != 0 {
		t.Errorf("tx commits=%d rollbacks=%d, want 1 and 0", repo.txCommits, repo.txRollbacks)
	}
}

func TestVerifyEmailAndCompleteSignUpReturnErrInvalidTokenOnDecryptFailure(t *testing.T) {
	cipher := newTestEmailCipher(t)
	wrongPurposeToken, err := cipher.Encrypt("alice@example.com", crypto.PurposeEmailChange)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	repo := &fakeAuthRepo{
		getVerificationTokenFn: func(_ context.Context, hash string) (db.VerificationToken, error) {
			return db.VerificationToken{
				ID:        uuid.New(),
				TokenHash: hash,
				Purpose:   tokenPurposeSignup,
				ExpiresAt: pgtype.Timestamptz{Time: time.Now().Add(time.Hour), Valid: true},
			}, nil
		},
	}
	svc := NewAuthService(repo, cipher, auth.NewTokenService([]byte("test-secret-0123456789abcdef0123"), time.Minute), time.Hour)

	if _, err := svc.VerifyEmail(context.Background(), wrongPurposeToken); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("VerifyEmail err = %v, want ErrInvalidToken", err)
	}
	if _, err := svc.CompleteSignUp(context.Background(), wrongPurposeToken, "alice", "valid-password-123"); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("CompleteSignUp err = %v, want ErrInvalidToken", err)
	}
}

func TestLogoutTokenVersionIncrementConditions(t *testing.T) {
	userID := uuid.New()
	tests := []struct {
		name     string
		rt       db.RefreshToken
		wantIncr bool
	}{
		{
			name: "active refresh token increments token_version",
			rt: db.RefreshToken{
				ID:        uuid.New(),
				FamilyID:  uuid.New(),
				UserID:    userID,
				ExpiresAt: pgtype.Timestamptz{Time: time.Now().Add(time.Hour), Valid: true},
			},
			wantIncr: true,
		},
		{
			name: "revoked refresh token does not increment token_version",
			rt: db.RefreshToken{
				ID:        uuid.New(),
				FamilyID:  uuid.New(),
				UserID:    userID,
				RevokedAt: pgtype.Timestamptz{Time: time.Now().Add(-time.Minute), Valid: true},
				ExpiresAt: pgtype.Timestamptz{Time: time.Now().Add(time.Hour), Valid: true},
			},
			wantIncr: false,
		},
		{
			name: "expired refresh token does not increment token_version",
			rt: db.RefreshToken{
				ID:        uuid.New(),
				FamilyID:  uuid.New(),
				UserID:    userID,
				ExpiresAt: pgtype.Timestamptz{Time: time.Now().Add(-time.Minute), Valid: true},
			},
			wantIncr: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var incremented bool
			repo := &fakeAuthRepo{
				getRefreshForUpdateFn: func(_ context.Context, _ string) (db.RefreshToken, error) {
					return tt.rt, nil
				},
				incrementTokenVersionFn: func(_ context.Context, got uuid.UUID) error {
					incremented = (got == userID)
					return nil
				},
			}
			svc := NewAuthService(repo, newTestEmailCipher(t), auth.NewTokenService([]byte("test-secret-0123456789abcdef0123"), time.Minute), time.Hour)
			if err := svc.Logout(context.Background(), "some-refresh-token"); err != nil {
				t.Fatalf("Logout: %v", err)
			}
			if incremented != tt.wantIncr {
				t.Errorf("incremented = %v, want %v", incremented, tt.wantIncr)
			}
		})
	}
}

func TestAuthService_WithClockExpiryBoundary(t *testing.T) {
	fixed := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	userID := uuid.New()

	for _, tt := range []struct {
		name     string
		expires  time.Time
		wantIncr bool
	}{
		{"expires exactly at now stays valid", fixed, true},
		{"expired 1ns before now is treated as expired", fixed.Add(-time.Nanosecond), false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var incremented bool
			repo := &fakeAuthRepo{
				getRefreshForUpdateFn: func(_ context.Context, _ string) (db.RefreshToken, error) {
					return db.RefreshToken{
						ID:        uuid.New(),
						FamilyID:  uuid.New(),
						UserID:    userID,
						ExpiresAt: pgtype.Timestamptz{Time: tt.expires, Valid: true},
					}, nil
				},
				incrementTokenVersionFn: func(_ context.Context, got uuid.UUID) error {
					incremented = (got == userID)
					return nil
				},
			}
			svc := NewAuthService(
				repo,
				newTestEmailCipher(t),
				auth.NewTokenService([]byte("test-secret-0123456789abcdef0123"), time.Minute),
				time.Hour,
				WithClock(func() time.Time { return fixed }),
				WithClock(nil), // nil must be ignored
			)
			if err := svc.Logout(context.Background(), "tok"); err != nil {
				t.Fatalf("Logout: %v", err)
			}
			if incremented != tt.wantIncr {
				t.Errorf("incremented = %v, want %v", incremented, tt.wantIncr)
			}
		})
	}
}
