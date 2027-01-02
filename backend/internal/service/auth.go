package service

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"golang.org/x/crypto/bcrypt"

	"github.com/travail/vellichor/backend/internal/auth"
	"github.com/travail/vellichor/backend/internal/crypto"
	db "github.com/travail/vellichor/backend/internal/db/sqlc"
	"github.com/travail/vellichor/backend/internal/googleauth"
	"github.com/travail/vellichor/backend/internal/httpmw"
	"github.com/travail/vellichor/backend/internal/repository"
)

const (
	verificationTokenTTL = time.Hour

	tokenPurposeSignup        = "signup"
	tokenPurposePasswordReset = "password_reset"
	tokenPurposeEmailChange   = "email_change"

	// dummyPasswordHash is a pre-generated bcrypt hash (cost bcrypt.DefaultCost)
	// compared when no real hash exists to equalize sign-in timing.
	dummyPasswordHash = "$2a$10$dIHPNAMBUOnrlpdU3r10juO67bzdqzKm3CZk56ef7ETCjCpyPelxm"

	nameSuffixLength          = 4
	maxNameAttempts           = 5
	maxResolveAttempts        = 3
	generatedNameRandomLength = 8
	nameSuffixAlphabet        = "abcdefghijklmnopqrstuvwxyz0123456789"
)

var errNoFreeName = errors.New("service: no free name found for the Google user")

type googleSignIn struct {
	provider googleauth.Provider
	states   *googleauth.StateSigner
}

// AuthOption configures optional behavior of AuthService.
type AuthOption func(*AuthService)

// WithClock overrides the clock used for token and session expiry checks.
func WithClock(now func() time.Time) AuthOption {
	return func(s *AuthService) {
		if now != nil {
			s.now = now
		}
	}
}

// AuthService implements signup, sign-in, session rotation, Google OAuth, and GetMe.
type AuthService struct {
	repo        repository.AuthRepository
	emailCipher *crypto.EmailCipher
	tokens      *auth.TokenService
	refreshTTL  time.Duration
	google      *googleSignIn
	now         func() time.Time
}

// NewAuthService creates an AuthService.
func NewAuthService(
	repo repository.AuthRepository,
	emailCipher *crypto.EmailCipher,
	tokens *auth.TokenService,
	refreshTTL time.Duration,
	opts ...AuthOption,
) *AuthService {
	s := &AuthService{
		repo:        repo,
		emailCipher: emailCipher,
		tokens:      tokens,
		refreshTTL:  refreshTTL,
		now:         time.Now,
	}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// EnableGoogle turns on Google sign-in operations.
func (s *AuthService) EnableGoogle(p googleauth.Provider, secret []byte) {
	s.google = &googleSignIn{provider: p, states: googleauth.NewStateSigner(secret)}
}

// SignUp creates a signup verification token unless the email already exists.
func (s *AuthService) SignUp(ctx context.Context, rawEmail string) error {
	email, err := validateAndNormalizeEmail(rawEmail)
	if err != nil {
		return invalidInput(err.Error())
	}

	if _, err := s.repo.GetUserByEmail(ctx, email); err == nil {
		// Silently succeed to prevent email enumeration.
		return nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}

	token, err := s.emailCipher.Encrypt(email, crypto.PurposeSignup)
	if err != nil {
		return err
	}
	emailHash := pgtype.Text{String: s.emailCipher.HashEmail(email), Valid: true}

	return s.repo.WithinTx(ctx, func(q db.Querier) error {
		if txErr := q.DeleteSignupVerificationTokensByEmailHash(ctx, emailHash); txErr != nil {
			return txErr
		}
		_, txErr := q.CreateVerificationToken(ctx, db.CreateVerificationTokenParams{
			ID:        uuid.New(),
			TokenHash: crypto.HashToken(token),
			Purpose:   tokenPurposeSignup,
			UserID:    pgtype.UUID{},
			EmailHash: emailHash,
			ExpiresAt: pgtype.Timestamptz{Time: s.now().Add(verificationTokenTTL), Valid: true},
		})
		return txErr
	})
}

// VerifyEmail checks that a verification token exists and has not expired.
func (s *AuthService) VerifyEmail(ctx context.Context, token string) (string, error) {
	if _, ok, err := s.lookupVerificationToken(ctx, s.repo, token, tokenPurposeSignup); err != nil {
		return "", err
	} else if !ok {
		return "", ErrInvalidToken
	}

	email, err := s.emailCipher.Decrypt(token, crypto.PurposeSignup)
	if err != nil {
		return "", ErrInvalidToken
	}
	return normalizeEmail(email), nil
}

// CompleteSignUp validates the token and inputs outside the transaction, runs
// token verification, user creation, and token consumption atomically, then
// issues a new session.
func (s *AuthService) CompleteSignUp(ctx context.Context, token, name, password string) (SessionResult, error) {
	// Pre-check token before running CPU-heavy bcrypt and decryption outside the transaction.
	if _, ok, err := s.lookupVerificationToken(ctx, s.repo, token, tokenPurposeSignup); err != nil {
		return SessionResult{}, err
	} else if !ok {
		return SessionResult{}, ErrInvalidToken
	}

	if err := ValidateUsername(name); err != nil {
		return SessionResult{}, invalidInput("invalid name: " + err.Error())
	}
	if err := ValidatePassword(password); err != nil {
		return SessionResult{}, invalidInput("invalid password: " + err.Error())
	}

	rawEmail, err := s.emailCipher.Decrypt(token, crypto.PurposeSignup)
	if err != nil {
		return SessionResult{}, ErrInvalidToken
	}
	email, err := validateAndNormalizeEmail(rawEmail)
	if err != nil {
		return SessionResult{}, invalidInput(err.Error())
	}

	// Run bcrypt outside WithinTx so no DB connection or lock is held during hashing.
	passwordHash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return SessionResult{}, err
	}

	var user db.User
	err = s.repo.WithinTx(ctx, func(q db.Querier) error {
		vt, ok, txErr := s.lookupVerificationToken(ctx, q, token, tokenPurposeSignup)
		if txErr != nil {
			return txErr
		}
		if !ok {
			return ErrInvalidToken
		}

		if _, txErr := q.GetUserByEmail(ctx, email); txErr == nil {
			return conflict("email already in use")
		} else if !errors.Is(txErr, pgx.ErrNoRows) {
			return txErr
		}
		if _, txErr := q.GetUserByName(ctx, name); txErr == nil {
			return conflict("name already in use")
		} else if !errors.Is(txErr, pgx.ErrNoRows) {
			return txErr
		}

		user, txErr = q.CreateUser(ctx, db.CreateUserParams{
			ID:           uuid.New(),
			Name:         name,
			Email:        email,
			PasswordHash: pgtype.Text{String: string(passwordHash), Valid: true},
			GoogleSub:    pgtype.Text{},
		})
		if txErr != nil {
			if repository.IsUniqueViolation(txErr, "") {
				return conflict("name or email already in use")
			}
			return txErr
		}

		affected, txErr := q.DeleteVerificationToken(ctx, vt.ID)
		if txErr != nil {
			return txErr
		}
		if affected == 0 {
			// Another concurrent request consumed the same token first.
			return ErrInvalidToken
		}
		return nil
	})
	if err != nil {
		return SessionResult{}, err
	}

	return s.issueSession(ctx, user)
}

// SignIn verifies credentials and issues session tokens.
func (s *AuthService) SignIn(ctx context.Context, email, password string) (SessionResult, error) {
	user, ok, err := s.findUserByEmail(ctx, email)
	if err != nil {
		return SessionResult{}, err
	}

	if !ok || !user.PasswordHash.Valid {
		_ = bcrypt.CompareHashAndPassword([]byte(dummyPasswordHash), []byte(password))
		return SessionResult{}, ErrInvalidCredentials
	}

	err = bcrypt.CompareHashAndPassword([]byte(user.PasswordHash.String), []byte(password))
	if errors.Is(err, bcrypt.ErrMismatchedHashAndPassword) {
		return SessionResult{}, ErrInvalidCredentials
	}
	if err != nil {
		return SessionResult{}, err
	}

	return s.issueSession(ctx, user)
}

// RefreshSession validates and rotates a refresh token.
//
// Two invariants are enforced:
//  1. When a consumed token is reused or its user no longer exists,
//     RevokeRefreshTokenFamily is committed (WithinTx returns nil) before
//     returning RefreshUnauthorizedClear.
//  2. When ConsumeRefreshToken affects 0 rows, a concurrent request won the
//     rotation, so RefreshUnauthorizedKeep is returned to avoid clearing the
//     winner's cookies.
func (s *AuthService) RefreshSession(ctx context.Context, rawToken string) (RefreshResult, error) {
	if rawToken == "" {
		return RefreshResult{Outcome: RefreshUnauthorizedClear}, nil
	}

	var result RefreshResult
	err := s.repo.WithinTx(ctx, func(q db.Querier) error {
		tokenHash := crypto.HashToken(rawToken)
		rt, txErr := q.GetRefreshTokenByHashForUpdate(ctx, tokenHash)
		if errors.Is(txErr, pgx.ErrNoRows) {
			result = RefreshResult{Outcome: RefreshUnauthorizedClear}
			return nil
		}
		if txErr != nil {
			return txErr
		}

		if rt.RevokedAt.Valid || rt.ExpiresAt.Time.Before(s.now()) {
			result = RefreshResult{Outcome: RefreshUnauthorizedClear}
			return nil
		}

		if rt.ConsumedAt.Valid {
			// Reuse of an already-rotated token: revoke and commit the family.
			if txErr := q.RevokeRefreshTokenFamily(ctx, rt.FamilyID); txErr != nil {
				return txErr
			}
			result = RefreshResult{Outcome: RefreshUnauthorizedClear}
			return nil
		}

		affected, txErr := q.ConsumeRefreshToken(ctx, rt.ID)
		if txErr != nil {
			return txErr
		}
		if affected == 0 {
			result = RefreshResult{Outcome: RefreshUnauthorizedKeep}
			return nil
		}

		user, txErr := q.GetUserByID(ctx, rt.UserID)
		if errors.Is(txErr, pgx.ErrNoRows) {
			// Revoke and commit the family before clearing cookies.
			if txErr := q.RevokeRefreshTokenFamily(ctx, rt.FamilyID); txErr != nil {
				return txErr
			}
			result = RefreshResult{Outcome: RefreshUnauthorizedClear}
			return nil
		}
		if txErr != nil {
			return txErr
		}

		newAccess, txErr := s.tokens.IssueSession(user.ID, user.TokenVersion, rt.FamilyID)
		if txErr != nil {
			return txErr
		}
		newRefresh, txErr := auth.GenerateRefreshToken()
		if txErr != nil {
			return txErr
		}
		meta := httpmw.RequestMetadataFromContext(ctx)
		if _, txErr := q.CreateRefreshToken(ctx, db.CreateRefreshTokenParams{
			ID:        uuid.New(),
			FamilyID:  rt.FamilyID,
			UserID:    user.ID,
			TokenHash: crypto.HashToken(newRefresh),
			ExpiresAt: pgtype.Timestamptz{Time: s.now().Add(s.refreshTTL), Valid: true},
			UserAgent: meta.UserAgent,
			IpAddress: meta.IPAddress,
		}); txErr != nil {
			return txErr
		}

		result = RefreshResult{
			Outcome: RefreshRotated,
			User:    userToDomain(user),
			Tokens: SessionTokens{
				AccessToken:  newAccess,
				RefreshToken: newRefresh,
			},
		}
		return nil
	})
	if err != nil {
		return RefreshResult{}, err
	}
	return result, nil
}

// Logout revokes the refresh token family if a valid token is supplied.
func (s *AuthService) Logout(ctx context.Context, rawToken string) error {
	if rawToken == "" {
		return nil
	}
	return s.repo.WithinTx(ctx, func(q db.Querier) error {
		rt, err := q.GetRefreshTokenByHashForUpdate(ctx, crypto.HashToken(rawToken))
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := q.RevokeRefreshTokenFamily(ctx, rt.FamilyID); err != nil {
			return err
		}
		if !rt.RevokedAt.Valid && !rt.ExpiresAt.Time.Before(s.now()) {
			return q.IncrementUserTokenVersion(ctx, rt.UserID)
		}
		return nil
	})
}

// AuthGoogle generates a signed state, stores its nonce hash, and returns the
// Google authorization URL along with the raw nonce to bind to the initiating
// browser via an HttpOnly cookie.
func (s *AuthService) AuthGoogle(ctx context.Context) (url.URL, string, error) {
	if s.google == nil {
		return url.URL{}, "", ErrGoogleNotEnabled
	}
	state, nonce, err := s.google.states.Issue()
	if err != nil {
		return url.URL{}, "", err
	}
	if err := s.repo.CreateOAuthState(ctx, db.CreateOAuthStateParams{
		NonceHash: crypto.HashToken(nonce),
		ExpiresAt: pgtype.Timestamptz{Time: s.now().Add(googleauth.StateTTL), Valid: true},
	}); err != nil {
		return url.URL{}, "", err
	}
	u, err := url.Parse(s.google.provider.AuthCodeURL(state))
	if err != nil {
		return url.URL{}, "", err
	}
	return *u, nonce, nil
}

// AuthGoogleCallback verifies state against cookieNonce (in constant time),
// consumes state, exchanges the authorization code, resolves or creates the
// user, and issues session tokens.
func (s *AuthService) AuthGoogleCallback(ctx context.Context, state, code, cookieNonce string) (SessionResult, error) {
	profile, err := s.verifyGoogleCallbackState(ctx, state, code, cookieNonce)
	if err != nil {
		return SessionResult{}, err
	}

	var user db.User
	resolved := false
	for attempt := 0; attempt < maxResolveAttempts && !resolved; attempt++ {
		var outcome googleOutcome
		user, outcome, err = s.resolveGoogleUser(ctx, profile)
		if err != nil {
			return SessionResult{}, err
		}
		switch outcome {
		case googleResolved:
			resolved = true
		case googleRejected:
			return SessionResult{}, ErrGoogleRejected
		}
	}
	if !resolved {
		return SessionResult{}, errors.New("service: Google user resolution kept losing races")
	}

	return s.issueSession(ctx, user)
}

func (s *AuthService) verifyGoogleCallbackState(ctx context.Context, state, code, cookieNonce string) (googleauth.Profile, error) {
	if s.google == nil {
		return googleauth.Profile{}, ErrGoogleNotEnabled
	}

	nonce, err := s.google.states.Verify(state)
	if err != nil {
		return googleauth.Profile{}, ErrInvalidOAuthState
	}
	// Check browser binding before ConsumeOAuthState so a cross-browser
	// attacker cannot burn the victim's stored state row.
	if cookieNonce == "" || subtle.ConstantTimeCompare([]byte(cookieNonce), []byte(nonce)) != 1 {
		return googleauth.Profile{}, ErrInvalidOAuthState
	}
	if _, err := s.repo.ConsumeOAuthState(ctx, crypto.HashToken(nonce)); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return googleauth.Profile{}, ErrInvalidOAuthState
		}
		return googleauth.Profile{}, err
	}

	profile, err := s.google.provider.Exchange(ctx, code)
	if errors.Is(err, googleauth.ErrInvalidCode) {
		return googleauth.Profile{}, ErrInvalidOAuthCode
	}
	if err != nil {
		return googleauth.Profile{}, err
	}
	return profile, nil
}

// GetMe returns the user for userID or ErrUserNotFound.
func (s *AuthService) GetMe(ctx context.Context, userID uuid.UUID) (User, error) {
	u, err := s.repo.GetUserByID(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrUserNotFound
	}
	if err != nil {
		return User{}, err
	}
	return userToDomain(u), nil
}

func (s *AuthService) issueSession(ctx context.Context, user db.User) (SessionResult, error) {
	familyID := uuid.New()
	accessToken, err := s.tokens.IssueSession(user.ID, user.TokenVersion, familyID)
	if err != nil {
		return SessionResult{}, err
	}
	refreshToken, err := auth.GenerateRefreshToken()
	if err != nil {
		return SessionResult{}, err
	}
	meta := httpmw.RequestMetadataFromContext(ctx)
	if _, err := s.repo.CreateRefreshToken(ctx, db.CreateRefreshTokenParams{
		ID:        uuid.New(),
		FamilyID:  familyID,
		UserID:    user.ID,
		TokenHash: crypto.HashToken(refreshToken),
		ExpiresAt: pgtype.Timestamptz{Time: s.now().Add(s.refreshTTL), Valid: true},
		UserAgent: meta.UserAgent,
		IpAddress: meta.IPAddress,
	}); err != nil {
		return SessionResult{}, err
	}
	return SessionResult{
		User: userToDomain(user),
		Tokens: SessionTokens{
			AccessToken:  accessToken,
			RefreshToken: refreshToken,
		},
	}, nil
}

type verificationTokenGetter interface {
	GetVerificationTokenByHash(ctx context.Context, tokenHash string) (db.VerificationToken, error)
}

func (s *AuthService) lookupVerificationToken(ctx context.Context, q verificationTokenGetter, token, expectedPurpose string) (db.VerificationToken, bool, error) {
	vt, err := q.GetVerificationTokenByHash(ctx, crypto.HashToken(token))
	if errors.Is(err, pgx.ErrNoRows) {
		return db.VerificationToken{}, false, nil
	}
	if err != nil {
		return db.VerificationToken{}, false, err
	}
	if vt.Purpose != expectedPurpose || vt.ExpiresAt.Time.Before(s.now()) {
		return db.VerificationToken{}, false, nil
	}
	return vt, true, nil
}

func (s *AuthService) findUserByEmail(ctx context.Context, email string) (db.User, bool, error) {
	if !isCleanEmail(email) {
		return db.User{}, false, nil
	}
	user, err := s.repo.GetUserByEmail(ctx, normalizeEmail(email))
	if errors.Is(err, pgx.ErrNoRows) {
		return db.User{}, false, nil
	}
	if err != nil {
		return db.User{}, false, err
	}
	return user, true, nil
}

type googleOutcome int

const (
	googleResolved googleOutcome = iota
	googleRejected
	googleRetry
)

func (s *AuthService) resolveGoogleUser(ctx context.Context, p googleauth.Profile) (db.User, googleOutcome, error) {
	user, err := s.repo.GetUserByGoogleSub(ctx, pgtype.Text{String: p.Sub, Valid: true})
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

	existing, found, err := s.findUserByEmail(ctx, email)
	if err != nil {
		return db.User{}, 0, err
	}
	if found {
		if existing.GoogleSub.Valid {
			if existing.GoogleSub.String == p.Sub {
				return existing, googleResolved, nil
			}
			return db.User{}, googleRejected, nil
		}
		linked, err := s.repo.LinkGoogleSub(ctx, db.LinkGoogleSubParams{
			ID:        existing.ID,
			GoogleSub: pgtype.Text{String: p.Sub, Valid: true},
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return db.User{}, googleRetry, nil
		}
		if err != nil {
			return db.User{}, 0, err
		}
		return linked, googleResolved, nil
	}

	name, err := s.freeGoogleUserName(ctx, p)
	if err != nil {
		return db.User{}, 0, err
	}
	created, err := s.repo.CreateUser(ctx, db.CreateUserParams{
		ID:        uuid.New(),
		Name:      name,
		Email:     email,
		GoogleSub: pgtype.Text{String: p.Sub, Valid: true},
	})
	if err != nil {
		if repository.IsUniqueViolation(err, "") {
			return db.User{}, googleRetry, nil
		}
		return db.User{}, 0, err
	}
	return created, googleResolved, nil
}

func (s *AuthService) freeGoogleUserName(ctx context.Context, p googleauth.Profile) (string, error) {
	base := googleBaseName(p)
	for attempt := 0; attempt < maxNameAttempts; attempt++ {
		candidate := base
		if attempt > 0 {
			candidate = withNameSuffix(base)
		}
		_, err := s.repo.GetUserByName(ctx, candidate)
		if errors.Is(err, pgx.ErrNoRows) {
			return candidate, nil
		}
		if err != nil {
			return "", err
		}
	}
	return "", fmt.Errorf("%w (base %q)", errNoFreeName, base)
}

func googleBaseName(p googleauth.Profile) string {
	local, _, _ := strings.Cut(strings.TrimSpace(p.Email), "@")
	for _, s := range []string{p.Name, local} {
		if name := NormalizeUsername(s); ValidateUsername(name) == nil {
			return name
		}
	}
	return "user-" + randomNameChars(generatedNameRandomLength)
}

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

func userToDomain(u db.User) User {
	return User{
		ID:        u.ID,
		Name:      u.Name,
		CreatedAt: u.CreatedAt.Time,
		UpdatedAt: u.UpdatedAt.Time,
	}
}
