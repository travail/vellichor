package handler

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	ht "github.com/ogen-go/ogen/http"
	"golang.org/x/crypto/bcrypt"

	"github.com/travail/vellichor/backend/internal/api"
	"github.com/travail/vellichor/backend/internal/auth"
	db "github.com/travail/vellichor/backend/internal/db/sqlc"
	"github.com/travail/vellichor/backend/internal/googleauth"
)

// stubProvider replaces Google. exchange decides what Exchange returns.
type stubProvider struct {
	exchange func(ctx context.Context, code string) (googleauth.Profile, error)
}

func (s stubProvider) AuthCodeURL(state string) string {
	return "https://accounts.example/auth?state=" + url.QueryEscape(state)
}

func (s stubProvider) Exchange(ctx context.Context, code string) (googleauth.Profile, error) {
	return s.exchange(ctx, code)
}

// profileProvider is a stub that always returns profile.
func profileProvider(profile googleauth.Profile) stubProvider {
	return stubProvider{exchange: func(context.Context, string) (googleauth.Profile, error) {
		return profile, nil
	}}
}

func enableGoogle(t *testing.T, h *Handler, p googleauth.Provider) {
	t.Helper()
	h.EnableGoogle(p, randomBytes(t, 32))
}

// validState gets a state the way the front end would: from AuthGoogle.
func validState(t *testing.T, h *Handler) string {
	t.Helper()
	res, err := h.AuthGoogle(context.Background())
	if err != nil {
		t.Fatalf("AuthGoogle: %v", err)
	}
	authURL, ok := res.(*api.AuthUrl)
	if !ok {
		t.Fatalf("AuthGoogle result = %T, want *api.AuthUrl", res)
	}
	state := authURL.AuthUrl.Query().Get("state")
	if state == "" {
		t.Fatalf("authUrl %q carries no state", authURL.AuthUrl.String())
	}
	return state
}

func callback(t *testing.T, h *Handler) (api.AuthGoogleCallbackRes, *auth.CookieJar, error) {
	t.Helper()
	ctx, jar := auth.WithCookieJarContext(context.Background())
	res, err := h.AuthGoogleCallback(ctx, &api.GoogleCallbackInput{
		Code:  "code",
		State: api.NewOptString(validState(t, h)),
	})
	return res, jar, err
}

func wantUser(t *testing.T, h *Handler, res api.AuthGoogleCallbackRes, jar *auth.CookieJar, err error) uuid.UUID {
	t.Helper()
	if err != nil {
		t.Fatalf("AuthGoogleCallback: %v", err)
	}
	u, ok := res.(*api.User)
	if !ok {
		t.Fatalf("response = %T (%+v), want *api.User", res, res)
	}
	acc, ok := cookieValueByName(jar, auth.AccessCookieName)
	if !ok {
		t.Fatalf("missing %s cookie", auth.AccessCookieName)
	}
	id, err := h.tokens.Parse(acc)
	if err != nil {
		t.Fatalf("Parse access cookie: %v", err)
	}
	if id != u.ID {
		t.Fatalf("access cookie subject = %s, want %s", id, u.ID)
	}
	return id
}

func wantBadRequest(t *testing.T, res api.AuthGoogleCallbackRes, err error, message string) {
	t.Helper()
	if err != nil {
		t.Fatalf("AuthGoogleCallback returned error: %v", err)
	}
	failure, ok := res.(*api.AuthGoogleCallbackBadRequest)
	if !ok {
		t.Fatalf("response = %T, want *api.AuthGoogleCallbackBadRequest", res)
	}
	if failure.Message != message {
		t.Fatalf("message = %q, want %q", failure.Message, message)
	}
}

func cleanupUserBySub(t *testing.T, h *Handler, sub string) {
	t.Helper()
	t.Cleanup(func() {
		if _, err := h.pool.Exec(context.Background(), "DELETE FROM users WHERE google_sub = $1", sub); err != nil {
			t.Logf("cleanup user with sub %s: %v", sub, err)
		}
	})
}

func newProfile(t *testing.T, h *Handler) googleauth.Profile {
	t.Helper()
	p := googleauth.Profile{
		Sub:           "sub-" + uuid.NewString(),
		Email:         uniqueEmail(),
		EmailVerified: true,
		Name:          "Google " + uuid.NewString()[:8], // normalized to "google-xxxxxxxx"
	}
	cleanupUserBySub(t, h, p.Sub)
	cleanupUserByEmail(t, h, p.Email)
	return p
}

func TestAuthGoogle_ReturnsAuthURLWithState(t *testing.T) {
	h := newTestHandler(t)
	enableGoogle(t, h, profileProvider(googleauth.Profile{}))

	res, err := h.AuthGoogle(context.Background())
	if err != nil {
		t.Fatalf("AuthGoogle: %v", err)
	}
	authURL, ok := res.(*api.AuthUrl)
	if !ok {
		t.Fatalf("AuthGoogle result = %T, want *api.AuthUrl", res)
	}
	if authURL.AuthUrl.Host != "accounts.example" || authURL.AuthUrl.Query().Get("state") == "" {
		t.Errorf("authUrl = %q, want the provider's URL carrying a state", authURL.AuthUrl.String())
	}
}

func TestGoogle_DisabledRespondsNotImplemented(t *testing.T) {
	h := &Handler{}

	if _, err := h.AuthGoogle(context.Background()); !errors.Is(err, ht.ErrNotImplemented) {
		t.Errorf("AuthGoogle error = %v, want ht.ErrNotImplemented", err)
	}
	_, err := h.AuthGoogleCallback(context.Background(), &api.GoogleCallbackInput{Code: "c"})
	if !errors.Is(err, ht.ErrNotImplemented) {
		t.Errorf("AuthGoogleCallback error = %v, want ht.ErrNotImplemented", err)
	}
}

func TestAuthGoogleCallback_State(t *testing.T) {
	h := &Handler{}
	called := false
	enableGoogle(t, h, stubProvider{exchange: func(context.Context, string) (googleauth.Profile, error) {
		called = true
		return googleauth.Profile{}, nil
	}})

	for name, state := range map[string]api.OptString{
		"missing":   {},
		"empty":     api.NewOptString(""),
		"malformed": api.NewOptString("not-a-state"),
		"forged":    api.NewOptString(strings.Repeat("A", 22) + "." + strings.Repeat("A", 43)),
	} {
		t.Run(name, func(t *testing.T) {
			res, err := h.AuthGoogleCallback(context.Background(), &api.GoogleCallbackInput{Code: "c", State: state})
			wantBadRequest(t, res, err, invalidStateMessage)
		})
	}
	if called {
		t.Error("Exchange was called although the state was invalid")
	}
}

func TestAuthGoogleCallback_StateFromAnotherSecretIsRejected(t *testing.T) {
	issuer := newTestHandler(t)
	enableGoogle(t, issuer, profileProvider(googleauth.Profile{}))
	state := validState(t, issuer)

	h := newTestHandler(t)
	enableGoogle(t, h, profileProvider(googleauth.Profile{}))
	res, err := h.AuthGoogleCallback(context.Background(), &api.GoogleCallbackInput{Code: "c", State: api.NewOptString(state)})
	wantBadRequest(t, res, err, invalidStateMessage)
}

func TestAuthGoogleCallback_StateReplayIsRejected(t *testing.T) {
	h := newTestHandler(t)
	p := newProfile(t, h)
	enableGoogle(t, h, profileProvider(p))

	state := validState(t, h)
	ctx1, jar1 := auth.WithCookieJarContext(context.Background())
	res1, err := h.AuthGoogleCallback(ctx1, &api.GoogleCallbackInput{Code: "c", State: api.NewOptString(state)})
	wantUser(t, h, res1, jar1, err)

	ctx2, _ := auth.WithCookieJarContext(context.Background())
	res2, err := h.AuthGoogleCallback(ctx2, &api.GoogleCallbackInput{Code: "c", State: api.NewOptString(state)})
	wantBadRequest(t, res2, err, invalidStateMessage)
}

func TestAuthGoogleCallback_ExchangeErrors(t *testing.T) {
	h := newTestHandler(t)

	t.Run("invalid code is a 400", func(t *testing.T) {
		enableGoogle(t, h, stubProvider{exchange: func(context.Context, string) (googleauth.Profile, error) {
			return googleauth.Profile{}, googleauth.ErrInvalidCode
		}})
		res, _, err := callback(t, h)
		wantBadRequest(t, res, err, invalidCodeMessage)
	})

	t.Run("any other error is a server error", func(t *testing.T) {
		boom := errors.New("google unreachable")
		enableGoogle(t, h, stubProvider{exchange: func(context.Context, string) (googleauth.Profile, error) {
			return googleauth.Profile{}, boom
		}})
		res, _, err := callback(t, h)
		if !errors.Is(err, boom) {
			t.Fatalf("error = %v (response %T), want %v", err, res, boom)
		}
	})
}

func TestAuthGoogleCallback(t *testing.T) {
	h := newTestHandler(t)
	ctx := context.Background()

	t.Run("a new user is created with the google sub", func(t *testing.T) {
		p := newProfile(t, h)
		enableGoogle(t, h, profileProvider(p))

		res, jar, err := callback(t, h)
		id := wantUser(t, h, res, jar, err)

		user, err := h.queries.GetUserByID(ctx, id)
		if err != nil {
			t.Fatalf("GetUserByID: %v", err)
		}
		if user.Email != p.Email || user.GoogleSub.String != p.Sub || user.Name != normalizeUsername(p.Name) {
			t.Errorf("user = %+v, want email %q, sub %q, name %q", user, p.Email, p.Sub, normalizeUsername(p.Name))
		}
		if user.PasswordHash.Valid {
			t.Error("a Google-only user must not have a password hash")
		}
	})

	t.Run("the same sub signs in as the same user even if the email changed", func(t *testing.T) {
		p := newProfile(t, h)
		enableGoogle(t, h, profileProvider(p))
		res, jar, err := callback(t, h)
		first := wantUser(t, h, res, jar, err)

		changed := p
		changed.Email = uniqueEmail()
		cleanupUserByEmail(t, h, changed.Email)
		enableGoogle(t, h, profileProvider(changed))
		res, jar, err = callback(t, h)
		second := wantUser(t, h, res, jar, err)

		if first != second {
			t.Errorf("second sign-in user = %s, want %s", second, first)
		}
	})

	t.Run("a verified email links to the existing password user", func(t *testing.T) {
		p := newProfile(t, h)
		existing := seedPasswordUser(t, h, p.Email, "correct-password")
		enableGoogle(t, h, profileProvider(p))

		res, jar, err := callback(t, h)
		if got := wantUser(t, h, res, jar, err); got != existing.ID {
			t.Fatalf("signed in as %s, want the existing user %s", got, existing.ID)
		}

		linked, err := h.queries.GetUserByID(ctx, existing.ID)
		if err != nil {
			t.Fatalf("GetUserByID: %v", err)
		}
		if linked.GoogleSub.String != p.Sub {
			t.Errorf("google_sub = %q, want %q", linked.GoogleSub.String, p.Sub)
		}
		if err := bcrypt.CompareHashAndPassword([]byte(linked.PasswordHash.String), []byte("correct-password")); err != nil {
			t.Errorf("the password no longer works after linking: %v", err)
		}
	})

	t.Run("an unverified email neither links nor creates", func(t *testing.T) {
		p := newProfile(t, h)
		p.EmailVerified = false
		existing := seedPasswordUser(t, h, p.Email, "correct-password")
		enableGoogle(t, h, profileProvider(p))

		res, _, err := callback(t, h)
		wantBadRequest(t, res, err, googleRejectedMessage)

		unlinked, err := h.queries.GetUserByID(ctx, existing.ID)
		if err != nil {
			t.Fatalf("GetUserByID: %v", err)
		}
		if unlinked.GoogleSub.Valid {
			t.Errorf("google_sub = %q, want unset", unlinked.GoogleSub.String)
		}

		fresh := newProfile(t, h)
		fresh.EmailVerified = false
		enableGoogle(t, h, profileProvider(fresh))
		res, _, err = callback(t, h)
		wantBadRequest(t, res, err, googleRejectedMessage)
		if _, err := h.queries.GetUserByGoogleSub(ctx, pgtype.Text{String: fresh.Sub, Valid: true}); err == nil {
			t.Error("a user was created for an unverified email")
		}
	})

	t.Run("an existing user linked to another sub is rejected", func(t *testing.T) {
		p := newProfile(t, h)
		existing := seedPasswordUser(t, h, p.Email, "correct-password")
		otherSub := "sub-" + uuid.NewString()
		cleanupUserBySub(t, h, otherSub)
		if _, err := h.queries.LinkGoogleSub(ctx, db.LinkGoogleSubParams{ID: existing.ID, GoogleSub: pgtype.Text{String: otherSub, Valid: true}}); err != nil {
			t.Fatalf("LinkGoogleSub: %v", err)
		}
		enableGoogle(t, h, profileProvider(p))

		res, _, err := callback(t, h)
		wantBadRequest(t, res, err, googleRejectedMessage)
	})

	t.Run("a name with nothing usable falls back to the email local part", func(t *testing.T) {
		p := newProfile(t, h)
		p.Name = "山田太郎"
		enableGoogle(t, h, profileProvider(p))

		res, jar, err := callback(t, h)
		id := wantUser(t, h, res, jar, err)
		user, err := h.queries.GetUserByID(ctx, id)
		if err != nil {
			t.Fatalf("GetUserByID: %v", err)
		}
		local, _, _ := strings.Cut(p.Email, "@")
		if want := normalizeUsername(local); user.Name != want {
			t.Errorf("name = %q, want %q", user.Name, want)
		}
		if err := ValidateUsername(user.Name); err != nil {
			t.Errorf("name %q is not valid: %v", user.Name, err)
		}
	})

	t.Run("a taken name gets a random suffix and a long name is cut", func(t *testing.T) {
		p := newProfile(t, h)
		p.Name = strings.Repeat("a", 80)
		taken := truncateRunes(p.Name, maxNameLength)
		if _, err := h.queries.CreateUser(ctx, db.CreateUserParams{ID: uuid.New(), Name: taken, Email: uniqueEmail()}); err != nil {
			t.Fatalf("CreateUser: %v", err)
		}
		t.Cleanup(func() { _, _ = h.pool.Exec(ctx, "DELETE FROM users WHERE name = $1", taken) })
		enableGoogle(t, h, profileProvider(p))

		res, jar, err := callback(t, h)
		id := wantUser(t, h, res, jar, err)
		user, err := h.queries.GetUserByID(ctx, id)
		if err != nil {
			t.Fatalf("GetUserByID: %v", err)
		}
		if err := ValidateUsername(user.Name); err != nil {
			t.Errorf("name %q is not valid: %v", user.Name, err)
		}
		if user.Name == taken || !strings.HasPrefix(user.Name, truncateRunes(p.Name, maxNameLength-1-nameSuffixLength)+"-") {
			t.Errorf("name = %q, want the base name plus a suffix", user.Name)
		}
	})
}

// linkRaceQuerier simulates a concurrent callback winning the link: before the
// handler's own LinkGoogleSub runs, it links raceSub to the same user.
type linkRaceQuerier struct {
	db.Querier
	raceSub string
	done    bool
}

func (q *linkRaceQuerier) LinkGoogleSub(ctx context.Context, arg db.LinkGoogleSubParams) (db.User, error) {
	if !q.done {
		q.done = true
		if _, err := q.Querier.LinkGoogleSub(ctx, db.LinkGoogleSubParams{ID: arg.ID, GoogleSub: pgtype.Text{String: q.raceSub, Valid: true}}); err != nil {
			return db.User{}, err
		}
	}
	return q.Querier.LinkGoogleSub(ctx, arg)
}

func TestAuthGoogleCallback_LinkRace(t *testing.T) {
	h := newTestHandler(t)

	t.Run("losing the link to the same sub still signs in", func(t *testing.T) {
		p := newProfile(t, h)
		existing := seedPasswordUser(t, h, p.Email, "correct-password")
		h.queries = &linkRaceQuerier{Querier: h.queries, raceSub: p.Sub}
		enableGoogle(t, h, profileProvider(p))

		res, jar, err := callback(t, h)
		if got := wantUser(t, h, res, jar, err); got != existing.ID {
			t.Errorf("signed in as %s, want %s", got, existing.ID)
		}
	})

	t.Run("losing the link to a different sub is rejected", func(t *testing.T) {
		p := newProfile(t, h)
		seedPasswordUser(t, h, p.Email, "correct-password")
		otherSub := "sub-" + uuid.NewString()
		cleanupUserBySub(t, h, otherSub)
		h.queries = &linkRaceQuerier{Querier: h.queries, raceSub: otherSub}
		enableGoogle(t, h, profileProvider(p))

		res, _, err := callback(t, h)
		wantBadRequest(t, res, err, googleRejectedMessage)
	})
}

// staleSubLookupQuerier makes the first GetUserByGoogleSub answer "not found"
// even though the user exists, as when a concurrent callback creates the user
// just after this request's sub lookup.
type staleSubLookupQuerier struct {
	db.Querier
	done bool
}

func (q *staleSubLookupQuerier) GetUserByGoogleSub(ctx context.Context, sub pgtype.Text) (db.User, error) {
	if !q.done {
		q.done = true
		return db.User{}, pgx.ErrNoRows
	}
	return q.Querier.GetUserByGoogleSub(ctx, sub)
}

func TestAuthGoogleCallback_SubLookupRacedByCreation(t *testing.T) {
	h := newTestHandler(t)
	p := newProfile(t, h)
	enableGoogle(t, h, profileProvider(p))
	res, jar, err := callback(t, h)
	created := wantUser(t, h, res, jar, err)

	// The user now exists with this sub and email, but the sub lookup misses
	// it. The email match carries the same sub, so it is the same account and
	// must not be rejected as "linked to another sub".
	h.queries = &staleSubLookupQuerier{Querier: h.queries}
	res, jar, err = callback(t, h)
	if got := wantUser(t, h, res, jar, err); got != created {
		t.Errorf("signed in as %s, want %s", got, created)
	}
}

func TestAuthGoogleCallback_ConcurrentSameSub(t *testing.T) {
	h := newTestHandler(t)

	t.Run("a new user", func(t *testing.T) {
		p := newProfile(t, h)
		enableGoogle(t, h, profileProvider(p))
		assertConcurrentCallbacksAgree(t, h)
	})

	t.Run("an existing password user", func(t *testing.T) {
		p := newProfile(t, h)
		seedPasswordUser(t, h, p.Email, "correct-password")
		enableGoogle(t, h, profileProvider(p))
		assertConcurrentCallbacksAgree(t, h)
	})
}

func assertConcurrentCallbacksAgree(t *testing.T, h *Handler) {
	t.Helper()
	const n = 4
	states := make([]string, n)
	for i := range states {
		states[i] = validState(t, h)
	}

	ids := make([]uuid.UUID, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			ctx, jar := auth.WithCookieJarContext(context.Background())
			res, err := h.AuthGoogleCallback(ctx, &api.GoogleCallbackInput{Code: "c", State: api.NewOptString(states[i])})
			if err != nil {
				errs[i] = err
				return
			}
			u, ok := res.(*api.User)
			if !ok {
				errs[i] = errors.New("response is not a User")
				return
			}
			acc, ok := cookieValueByName(jar, auth.AccessCookieName)
			if !ok {
				errs[i] = errors.New("missing access cookie")
				return
			}
			ids[i], errs[i] = h.tokens.Parse(acc)
			if errs[i] == nil && ids[i] != u.ID {
				errs[i] = errors.New("access cookie subject mismatch")
			}
		})
	}
	wg.Wait()

	for i := range n {
		if errs[i] != nil {
			t.Fatalf("callback %d: %v", i, errs[i])
		}
		if ids[i] != ids[0] {
			t.Errorf("callback %d signed in as %s, callback 0 as %s", i, ids[i], ids[0])
		}
	}
}

func TestGoogleEmailNormalizationAndBlank(t *testing.T) {
	h := newTestHandler(t)
	ctx := context.Background()

	t.Run("links case-insensitively to an existing password user", func(t *testing.T) {
		base := uniqueEmail()
		lower := "alice." + base
		existing := seedPasswordUser(t, h, lower, "correct-password")

		user, outcome, err := h.resolveGoogleUser(ctx, googleauth.Profile{
			Sub:           "sub-" + uuid.NewString(),
			Email:         "  ALICE." + strings.ToUpper(base) + " ",
			EmailVerified: true,
			Name:          "Alice",
		})
		if err != nil {
			t.Fatalf("resolveGoogleUser: %v", err)
		}
		if outcome != googleResolved || user.ID != existing.ID {
			t.Errorf("outcome = %v, user.ID = %s, want googleResolved and %s", outcome, user.ID, existing.ID)
		}
	})

	t.Run("rejects whitespace-only email after trimming", func(t *testing.T) {
		_, outcome, err := h.resolveGoogleUser(ctx, googleauth.Profile{
			Sub:           "sub-" + uuid.NewString(),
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
		"a" + strings.Repeat("_", 24) + "bcd", // cut to "a" plus underscores, stripped to "a"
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

	// The shortest possible result: the stem shrinks to a single character.
	if got := withNameSuffix("a" + strings.Repeat("_", 24) + "bcd"); len(got) != 6 {
		t.Errorf("withNameSuffix(a, 24 underscores, bcd) = %q, want 6 characters", got)
	}
}
