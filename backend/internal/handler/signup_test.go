package handler

import (
	"context"
	cryptorand "crypto/rand"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/travail/vellichor/backend/internal/api"
	"github.com/travail/vellichor/backend/internal/auth"
	"github.com/travail/vellichor/backend/internal/crypto"
	db "github.com/travail/vellichor/backend/internal/db/sqlc"
	"github.com/travail/vellichor/backend/internal/pagemeta"
	"github.com/travail/vellichor/backend/internal/repository"
	"github.com/travail/vellichor/backend/internal/service"
)

// testHandler embeds Handler and keeps test fixtures (pool, queries, tokens,
// emailCipher, meta, store) out of the production Handler struct.
type testHandler struct {
	*Handler

	pool        *pgxpool.Pool
	store       *repository.Store
	queries     db.Querier
	emailCipher *crypto.EmailCipher
	tokens      *auth.TokenService
	meta        pagemeta.Fetcher
	refreshTTL  time.Duration
}

// setPageMetaFetcher replaces the bookmark service with one backed by a
// pagemeta.Worker using f, so tests can trigger async metadata processing.
func (h *testHandler) setPageMetaFetcher(f pagemeta.Fetcher) *pagemeta.Worker {
	h.meta = f
	w := pagemeta.NewWorker(h.store, f)
	h.bookmarks = service.NewBookmarkService(
		h.store,
		service.WithPageMetaNotifier(w.Notify),
		service.WithPageMetaLeaseSeconds(pagemeta.DefaultLeaseSeconds),
	)
	return w
}

// setAuthRepo replaces the auth service with one backed by repo (used by race tests).
func (h *testHandler) setAuthRepo(repo repository.AuthRepository) {
	h.auth = service.NewAuthService(repo, h.emailCipher, h.tokens, h.refreshTTL)
}

// seedPageWithMeta creates a page if absent and fills empty metadata columns.
// Replaces direct calls to the removed UpsertPage query in test fixtures.
func seedPageWithMeta(t *testing.T, q db.Querier, rawURL string, title, description pgtype.Text) db.Page {
	t.Helper()
	ctx := context.Background()
	page, err := q.GetOrCreatePage(ctx, db.GetOrCreatePageParams{
		ID:  uuid.New(),
		Url: rawURL,
	})
	if err != nil {
		t.Fatalf("GetOrCreatePage(%s): %v", rawURL, err)
	}
	if title.Valid || description.Valid {
		page, err = q.UpdatePageMetaIfEmpty(ctx, db.UpdatePageMetaIfEmptyParams{
			ID:          page.ID,
			Title:       title,
			Description: description,
		})
		if err != nil {
			t.Fatalf("UpdatePageMetaIfEmpty(%s): %v", rawURL, err)
		}
	}
	return page
}

const (
	maxEmailLength    = 255
	maxNameLength     = 30
	minPasswordLength = 12
	maxPasswordBytes  = 72
)

// checkTestDatabaseURL reports whether dsn names a database the tests may
// write to: its name must end in "_test". The tests insert and delete rows, so
// a URL that points at the development database by mistake must fail rather
// than run.
func checkTestDatabaseURL(dsn string) error {
	cfg, err := pgconn.ParseConfig(dsn)
	if err != nil {
		return fmt.Errorf("parse TEST_DATABASE_URL: %w", err)
	}
	if !strings.HasSuffix(cfg.Database, "_test") {
		return fmt.Errorf("TEST_DATABASE_URL must name a database ending in _test, got %q", cfg.Database)
	}
	return nil
}

// newTestHandler builds a Handler backed by the Postgres instance pointed to
// by TEST_DATABASE_URL (the test database that "make test" and CI's
// backend-test job migrate). The tests do not read DATABASE_URL, which is the
// development database. If TEST_DATABASE_URL is not set, the test is skipped,
// except under CI (the CI environment variable is set), where it fails so
// that a lost variable cannot turn the build green without running them.
func newTestHandler(t *testing.T) *testHandler {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		if os.Getenv("CI") != "" {
			t.Fatal("TEST_DATABASE_URL is not set, but it is required under CI")
		}
		t.Skip("TEST_DATABASE_URL not set, skipping integration test (run \"make test\")")
	}
	if err := checkTestDatabaseURL(dsn); err != nil {
		t.Fatal(err)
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

	store := repository.NewStore(pool)
	tokens := auth.NewTokenService(randomBytes(t, 32), 15*time.Minute)
	refreshTTL := 30 * 24 * time.Hour
	sessionCfg := auth.SessionCookieConfig{
		Secure:     false,
		AccessTTL:  15 * time.Minute,
		RefreshTTL: refreshTTL,
	}
	handler := New(
		service.NewBookmarkService(store),
		service.NewAuthService(store, cipher, tokens, refreshTTL),
		service.NewTagService(store),
		WithSessionCookieConfig(sessionCfg),
	)
	return &testHandler{
		Handler:     handler,
		pool:        pool,
		store:       store,
		queries:     store,
		emailCipher: cipher,
		tokens:      tokens,
		refreshTTL:  refreshTTL,
	}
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
	// 5 + 20 characters: a valid user name (lowercase hex, at most 30 characters).
	return "test-" + strings.ReplaceAll(uuid.New().String(), "-", "")[:20]
}

// seedVerificationToken creates a verification token the same way SignUp
// does, and returns the plaintext token string. Handler does not expose the
// token it generates internally (by design, it is never sent back to the
// caller), so tests exercising VerifyEmail/CompleteSignUp seed one directly
// using the handler's own cipher and queries.
func seedVerificationToken(t *testing.T, h *testHandler, email string, expiresAt time.Time) string {
	t.Helper()
	ctx := context.Background()

	token, err := h.emailCipher.Encrypt(email, crypto.PurposeSignup)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	_, err = h.queries.CreateVerificationToken(ctx, db.CreateVerificationTokenParams{
		ID:        uuid.New(),
		TokenHash: crypto.HashToken(token),
		Purpose:   "signup",
		UserID:    pgtype.UUID{},
		EmailHash: pgtype.Text{String: h.emailCipher.HashEmail(email), Valid: true},
		ExpiresAt: pgtype.Timestamptz{Time: expiresAt, Valid: true},
	})
	if err != nil {
		t.Fatalf("CreateVerificationToken: %v", err)
	}
	return token
}

func cleanupUserByEmail(t *testing.T, h *testHandler, email string) {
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

	t.Run("repeated signup for the same email replaces pending token case-insensitively", func(t *testing.T) {
		email := uniqueEmail()
		upper := "  " + strings.ToUpper(email) + "  "

		for _, input := range []string{email, upper} {
			res, err := h.SignUp(ctx, &api.SignUpInput{Email: input})
			if err != nil {
				t.Fatalf("SignUp(%q): %v", input, err)
			}
			if _, ok := res.(*api.SignUpNoContent); !ok {
				t.Fatalf("SignUp(%q) result = %#v, want *api.SignUpNoContent", input, res)
			}
		}

		var count int
		emailHash := h.emailCipher.HashEmail(email)
		if err := h.pool.QueryRow(ctx, "SELECT COUNT(*) FROM verification_tokens WHERE purpose = 'signup' AND email_hash = $1", emailHash).Scan(&count); err != nil {
			t.Fatalf("count signup tokens by email_hash: %v", err)
		}
		if count != 1 {
			t.Errorf("pending signup token count = %d, want 1", count)
		}
	})

	t.Run("email already registered returns 204 without creating a verification token", func(t *testing.T) {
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
		if after != before {
			t.Errorf("verification_tokens count = %d, want %d (must not create token for existing email)", after, before)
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
		if _, ok := res.(*api.VerifyEmailBadRequest); !ok {
			t.Fatalf("VerifyEmail result = %#v, want *api.VerifyEmailBadRequest", res)
		}
	})

	t.Run("expired token is rejected", func(t *testing.T) {
		email := uniqueEmail()
		token := seedVerificationToken(t, h, email, time.Now().Add(-time.Minute))

		res, err := h.VerifyEmail(ctx, api.VerifyEmailParams{Token: token})
		if err != nil {
			t.Fatalf("VerifyEmail: %v", err)
		}
		if _, ok := res.(*api.VerifyEmailBadRequest); !ok {
			t.Fatalf("VerifyEmail result = %#v, want *api.VerifyEmailBadRequest", res)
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

		callCtx, jar := auth.WithCookieJarContext(ctx)
		res, err := h.CompleteSignUp(callCtx, &api.CompleteSignUpInput{
			Token:    token,
			Name:     name,
			Password: "correct horse battery staple",
		})
		if err != nil {
			t.Fatalf("CompleteSignUp: %v", err)
		}
		gotUser, ok := res.(*api.User)
		if !ok {
			t.Fatalf("CompleteSignUp result = %#v, want *api.User", res)
		}

		user, err := h.queries.GetUserByEmail(ctx, email)
		if err != nil {
			t.Fatalf("GetUserByEmail: %v", err)
		}
		if user.Name != name || gotUser.ID != user.ID {
			t.Errorf("created user = (%s, %q), want (%s, %q)", gotUser.ID, user.Name, user.ID, name)
		}

		acc, ok := cookieValueByName(jar, auth.AccessCookieName)
		if !ok {
			t.Fatalf("missing %s cookie", auth.AccessCookieName)
		}
		gotClaims, err := h.tokens.Parse(acc)
		if err != nil {
			t.Fatalf("parse issued access JWT: %v", err)
		}
		if gotClaims.UserID != user.ID {
			t.Errorf("JWT subject = %q, want %q", gotClaims.UserID, user.ID)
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

	t.Run("an invalid name is rejected and nothing is consumed", func(t *testing.T) {
		email := uniqueEmail()
		token := seedVerificationToken(t, h, email, time.Now().Add(time.Hour))
		cleanupUserByEmail(t, h, email)

		for name, input := range map[string]string{
			"empty":       "",
			"blank":       "   ",
			"too short":   "ab",
			"too long":    strings.Repeat("a", maxNameLength+1),
			"uppercase":   "Alice",
			"with space":  "alice smith",
			"with slash":  "alice/smith",
			"with at":     "@alice",
			"with dot":    "alice.smith",
			"japanese":    "山田太郎",
			"leading -":   "-alice",
			"trailing _":  "alice_",
			"reserved":    "admin",
			"with a tab":  "alice\tsmith",
			"with a NUL":  "alice\x00smith",
			"url encoded": "alice%2Fsmith",
		} {
			res, err := h.CompleteSignUp(ctx, &api.CompleteSignUpInput{
				Token:    token,
				Name:     input,
				Password: "correct horse battery staple",
			})
			if err != nil {
				t.Fatalf("%s: CompleteSignUp: %v", name, err)
			}
			bad, ok := res.(*api.CompleteSignUpBadRequest)
			if !ok {
				t.Fatalf("%s: CompleteSignUp result = %#v, want *api.CompleteSignUpBadRequest", name, res)
			}
			if !strings.HasPrefix(bad.Message, "invalid name: ") {
				t.Errorf("%s: message = %q, want it to start with %q", name, bad.Message, "invalid name: ")
			}
		}

		// 11 Japanese characters are 33 bytes: the reason is the characters, not the length.
		res, err := h.CompleteSignUp(ctx, &api.CompleteSignUpInput{
			Token:    token,
			Name:     strings.Repeat("あ", 11),
			Password: "correct horse battery staple",
		})
		if err != nil {
			t.Fatalf("CompleteSignUp: %v", err)
		}
		if bad, ok := res.(*api.CompleteSignUpBadRequest); !ok || !strings.Contains(bad.Message, "may contain only") {
			t.Errorf("CompleteSignUp result = %#v, want a 400 about the characters", res)
		}

		if _, err := h.queries.GetUserByEmail(ctx, email); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("a user was created for an invalid name, err=%v", err)
		}
		if _, err := h.queries.GetVerificationTokenByHash(ctx, crypto.HashToken(token)); err != nil {
			t.Errorf("the verification token must stay usable after an invalid name, got err=%v", err)
		}
	})

	t.Run("a password out of bounds is rejected and nothing is consumed", func(t *testing.T) {
		email := uniqueEmail()
		token := seedVerificationToken(t, h, email, time.Now().Add(time.Hour))
		cleanupUserByEmail(t, h, email)

		for name, password := range map[string]string{
			"empty":     "",
			"too short": strings.Repeat("a", minPasswordLength-1),
			"too long":  strings.Repeat("a", maxPasswordBytes+1),
			"75 bytes":  strings.Repeat("あ", 25),
		} {
			res, err := h.CompleteSignUp(ctx, &api.CompleteSignUpInput{
				Token:    token,
				Name:     uniqueName(),
				Password: password,
			})
			if err != nil {
				t.Fatalf("%s: CompleteSignUp: %v", name, err)
			}
			bad, ok := res.(*api.CompleteSignUpBadRequest)
			if !ok {
				t.Fatalf("%s: CompleteSignUp result = %#v, want *api.CompleteSignUpBadRequest", name, res)
			}
			if !strings.HasPrefix(bad.Message, "invalid password: ") {
				t.Errorf("%s: message = %q, want it to start with %q", name, bad.Message, "invalid password: ")
			}
		}

		if _, err := h.queries.GetUserByEmail(ctx, email); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("a user was created for an invalid password, err=%v", err)
		}
		if _, err := h.queries.GetVerificationTokenByHash(ctx, crypto.HashToken(token)); err != nil {
			t.Errorf("the verification token must stay usable after an invalid password, got err=%v", err)
		}
	})

	t.Run("a password on the bounds is accepted", func(t *testing.T) {
		for name, password := range map[string]string{
			"12 characters":          strings.Repeat("a", minPasswordLength),
			"12 Japanese characters": strings.Repeat("あ", minPasswordLength),
			"72 bytes":               strings.Repeat("a", maxPasswordBytes),
		} {
			email := uniqueEmail()
			token := seedVerificationToken(t, h, email, time.Now().Add(time.Hour))
			cleanupUserByEmail(t, h, email)

			callCtx, _ := auth.WithCookieJarContext(ctx)
			res, err := h.CompleteSignUp(callCtx, &api.CompleteSignUpInput{
				Token:    token,
				Name:     uniqueName(),
				Password: password,
			})
			if err != nil {
				t.Fatalf("%s: CompleteSignUp: %v", name, err)
			}
			if _, ok := res.(*api.User); !ok {
				t.Errorf("%s: CompleteSignUp result = %#v, want *api.User", name, res)
			}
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

func TestSignUpEmailValidationAndNormalization(t *testing.T) {
	h := newTestHandler(t)
	ctx := context.Background()

	t.Run("SignUp rejects overly long, NUL, and invalid UTF-8 emails with 400", func(t *testing.T) {
		longEmail := strings.Repeat("a", maxEmailLength) + "@example.com"
		for _, email := range []string{longEmail, "a@example.com\x00", "a@example.com\xff"} {
			res, err := h.SignUp(ctx, &api.SignUpInput{Email: email})
			if err != nil {
				t.Fatalf("SignUp(%q): %v", email, err)
			}
			if _, ok := res.(*api.SignUpBadRequest); !ok {
				t.Errorf("SignUp(%q) = %#v, want *api.SignUpBadRequest", email, res)
			}
		}
	})

	t.Run("CompleteSignUp rejects overly long or NUL emails in tokens with 400", func(t *testing.T) {
		longEmail := strings.Repeat("a", maxEmailLength) + "@example.com"
		for _, email := range []string{longEmail, "a@example.com\x00"} {
			token := seedVerificationToken(t, h, email, time.Now().Add(time.Hour))
			res, err := h.CompleteSignUp(ctx, &api.CompleteSignUpInput{
				Token:    token,
				Name:     uniqueName(),
				Password: "correct horse battery staple",
			})
			if err != nil {
				t.Fatalf("CompleteSignUp(%q): %v", email, err)
			}
			if _, ok := res.(*api.CompleteSignUpBadRequest); !ok {
				t.Errorf("CompleteSignUp(%q) = %#v, want *api.CompleteSignUpBadRequest", email, res)
			}
		}
	})

	t.Run("SignUp, VerifyEmail, and CompleteSignUp normalize email to lowercase", func(t *testing.T) {
		base := uniqueEmail()
		upper := "Alice." + strings.ToUpper(base)
		lower := "alice." + strings.ToLower(base)
		cleanupUserByEmail(t, h, lower)

		token := seedVerificationToken(t, h, upper, time.Now().Add(time.Hour))

		verifyRes, err := h.VerifyEmail(ctx, api.VerifyEmailParams{Token: token})
		if err != nil {
			t.Fatalf("VerifyEmail: %v", err)
		}
		verified, ok := verifyRes.(*api.VerifyEmailResult)
		if !ok || verified.Email != lower {
			t.Fatalf("VerifyEmail = %#v, want email %q", verifyRes, lower)
		}

		callCtx, _ := auth.WithCookieJarContext(ctx)
		completeRes, err := h.CompleteSignUp(callCtx, &api.CompleteSignUpInput{
			Token:    token,
			Name:     uniqueName(),
			Password: "correct horse battery staple",
		})
		if err != nil {
			t.Fatalf("CompleteSignUp: %v", err)
		}
		if _, ok := completeRes.(*api.User); !ok {
			t.Fatalf("CompleteSignUp = %#v, want *api.User", completeRes)
		}

		dupRes, err := h.SignUp(ctx, &api.SignUpInput{Email: upper})
		if err != nil {
			t.Fatalf("SignUp duplicate: %v", err)
		}
		if _, ok := dupRes.(*api.SignUpNoContent); !ok {
			t.Errorf("SignUp duplicate = %#v, want *api.SignUpNoContent", dupRes)
		}
	})
}
