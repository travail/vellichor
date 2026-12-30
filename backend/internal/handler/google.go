package handler

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/travail/vellichor/backend/internal/api"
	"github.com/travail/vellichor/backend/internal/crypto"
	db "github.com/travail/vellichor/backend/internal/db/sqlc"
	"github.com/travail/vellichor/backend/internal/googleauth"
)

const (
	// nameSuffixLength is the number of random characters appended to a name
	// that is already taken (after a "-").
	nameSuffixLength = 4
	// maxNameAttempts bounds the GetUserByName pre-checks made while choosing a
	// name for a new user.
	maxNameAttempts = 5
	// maxResolveAttempts bounds how often the user resolution is started over
	// after losing a race with a concurrent request.
	maxResolveAttempts = 3
)

const (
	invalidStateMessage   = "invalid state"
	invalidCodeMessage    = "invalid authorization code"
	googleRejectedMessage = "unable to sign in with this Google account"
)

const nameSuffixAlphabet = "abcdefghijklmnopqrstuvwxyz0123456789"

// errNoFreeName means every candidate name tried was already taken.
var errNoFreeName = errors.New("handler: no free name found for the Google user")

// googleSignIn is what the Google sign-in operations need beyond the rest of
// the Handler. It is nil until EnableGoogle is called.
type googleSignIn struct {
	provider googleauth.Provider
	states   *googleauth.StateSigner
}

// EnableGoogle turns on the Google sign-in operations. secret is the key
// material the OAuth2 state signing key is derived from. Until it is called,
// authGoogle and authGoogleCallback respond 501 Not Implemented.
func (h *Handler) EnableGoogle(p googleauth.Provider, secret []byte) {
	h.google = &googleSignIn{provider: p, states: googleauth.NewStateSigner(secret)}
}

// AuthGoogle returns the Google authorization URL, carrying a freshly signed
// state whose nonce hash is stored for one-time consumption on callback.
func (h *Handler) AuthGoogle(ctx context.Context) (api.AuthGoogleRes, error) {
	if h.google == nil {
		return h.UnimplementedHandler.AuthGoogle(ctx)
	}
	state, nonce, err := h.google.states.Issue()
	if err != nil {
		return nil, err
	}
	if err := h.queries.CreateOAuthState(ctx, db.CreateOAuthStateParams{
		NonceHash: crypto.HashToken(nonce),
		ExpiresAt: pgtype.Timestamptz{Time: time.Now().Add(googleauth.StateTTL), Valid: true},
	}); err != nil {
		return nil, err
	}
	u, err := url.Parse(h.google.provider.AuthCodeURL(state))
	if err != nil {
		return nil, err
	}
	return &api.AuthUrl{AuthUrl: *u}, nil
}

// AuthGoogleCallback verifies and consumes the state once, exchanges the
// authorization code for the user's Google profile, links or creates the
// matching user, and issues session cookies.
func (h *Handler) AuthGoogleCallback(ctx context.Context, req *api.GoogleCallbackInput) (api.AuthGoogleCallbackRes, error) {
	if h.google == nil {
		return h.UnimplementedHandler.AuthGoogleCallback(ctx, req)
	}

	nonce, err := h.google.states.Verify(req.State.Or(""))
	if err != nil {
		return &api.AuthGoogleCallbackBadRequest{Message: invalidStateMessage}, nil
	}
	if _, err := h.queries.ConsumeOAuthState(ctx, crypto.HashToken(nonce)); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return &api.AuthGoogleCallbackBadRequest{Message: invalidStateMessage}, nil
		}
		return nil, err
	}

	profile, err := h.google.provider.Exchange(ctx, req.Code)
	if errors.Is(err, googleauth.ErrInvalidCode) {
		return &api.AuthGoogleCallbackBadRequest{Message: invalidCodeMessage}, nil
	}
	if err != nil {
		return nil, err
	}

	var user db.User
	resolved := false
	for attempt := 0; attempt < maxResolveAttempts && !resolved; attempt++ {
		var outcome googleOutcome
		user, outcome, err = h.resolveGoogleUser(ctx, profile)
		if err != nil {
			return nil, err
		}
		switch outcome {
		case googleResolved:
			resolved = true
		case googleRejected:
			return &api.AuthGoogleCallbackBadRequest{Message: googleRejectedMessage}, nil
		}
	}
	if !resolved {
		return nil, errors.New("handler: Google user resolution kept losing races")
	}

	userResp, err := h.issueSession(ctx, user)
	if err != nil {
		return nil, err
	}
	return userResp, nil
}

type googleOutcome int

const (
	// googleResolved: the returned user is the one to sign in.
	googleResolved googleOutcome = iota
	// googleRejected: this Google account must not sign in as anyone.
	googleRejected
	// googleRetry: a concurrent request changed the data underneath; start over.
	googleRetry
)

// resolveGoogleUser finds the user a Google profile signs in as, in this order:
//
//  1. the user whose google_sub matches (the sub is the identity; the email may
//     have changed since);
//  2. otherwise the profile must carry a verified email, or it is rejected;
//  3. the user with the same email, linked to this sub if none is linked yet
//     (a different linked sub rejects);
//  4. otherwise a new user.
//
// Linking by email is safe only because users.email holds addresses proven by
// the signup verification token, and Google vouches for email_verified.
func (h *Handler) resolveGoogleUser(ctx context.Context, p googleauth.Profile) (db.User, googleOutcome, error) {
	user, err := h.queries.GetUserByGoogleSub(ctx, pgtype.Text{String: p.Sub, Valid: true})
	if err == nil {
		return user, googleResolved, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return db.User{}, 0, err
	}

	email := normalizeEmail(p.Email)
	if !p.EmailVerified || email == "" {
		return db.User{}, googleRejected, nil
	}

	existing, found, err := h.findUserByEmail(ctx, email)
	if err != nil {
		return db.User{}, 0, err
	}
	if found {
		if existing.GoogleSub.Valid {
			if existing.GoogleSub.String == p.Sub {
				// A concurrent request created or linked this very user
				// after the sub lookup above; it is the same account.
				return existing, googleResolved, nil
			}
			return db.User{}, googleRejected, nil
		}
		linked, err := h.queries.LinkGoogleSub(ctx, db.LinkGoogleSubParams{
			ID:        existing.ID,
			GoogleSub: pgtype.Text{String: p.Sub, Valid: true},
		})
		if errors.Is(err, pgx.ErrNoRows) {
			// Another request linked a sub first. Start over: the same sub is
			// then found in step 1, a different one is rejected in step 3.
			return db.User{}, googleRetry, nil
		}
		if err != nil {
			return db.User{}, 0, err
		}
		return linked, googleResolved, nil
	}

	name, err := h.freeGoogleUserName(ctx, p)
	if err != nil {
		return db.User{}, 0, err
	}
	created, err := h.queries.CreateUser(ctx, db.CreateUserParams{
		ID:        uuid.New(),
		Name:      name,
		Email:     email,
		GoogleSub: pgtype.Text{String: p.Sub, Valid: true},
	})
	if err != nil {
		if isUniqueViolation(err, "") {
			// A concurrent request took the name, the email, or this sub.
			return db.User{}, googleRetry, nil
		}
		return db.User{}, 0, err
	}
	return created, googleResolved, nil
}

// freeGoogleUserName picks a name for a new Google user that no existing user
// has. A name still lost to a concurrent request is caught by the unique
// violation on CreateUser, which restarts the resolution and so draws a new
// name.
func (h *Handler) freeGoogleUserName(ctx context.Context, p googleauth.Profile) (string, error) {
	base := googleBaseName(p)
	for attempt := 0; attempt < maxNameAttempts; attempt++ {
		candidate := base
		if attempt > 0 {
			candidate = withNameSuffix(base)
		}
		_, err := h.queries.GetUserByName(ctx, candidate)
		if errors.Is(err, pgx.ErrNoRows) {
			return candidate, nil
		}
		if err != nil {
			return "", err
		}
	}
	return "", fmt.Errorf("%w (base %q)", errNoFreeName, base)
}

// generatedNameRandomLength is the number of random characters of the name
// generated when neither the Google name nor the email gives a valid one.
const generatedNameRandomLength = 8

// googleBaseName is the first of these that passes ValidateUsername: the
// normalized Google display name, the normalized part of the email before
// "@", and a generated "user-xxxxxxxx".
func googleBaseName(p googleauth.Profile) string {
	local, _, _ := strings.Cut(strings.TrimSpace(p.Email), "@")
	for _, s := range []string{p.Name, local} {
		if name := normalizeUsername(s); ValidateUsername(name) == nil {
			return name
		}
	}
	return "user-" + randomNameChars(generatedNameRandomLength)
}

// withNameSuffix appends "-" and random characters to base, shortening base so
// the result still fits in maxNameLength and stays a valid name.
func withNameSuffix(base string) string {
	stem := trimNameEdges(truncateRunes(base, maxNameLength-1-nameSuffixLength))
	return stem + "-" + randomNameChars(nameSuffixLength)
}

func randomNameChars(n int) string {
	chars := make([]byte, n)
	for i := range chars {
		chars[i] = nameSuffixAlphabet[rand.IntN(len(nameSuffixAlphabet))]
	}
	return string(chars)
}
