package service

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/travail/vellichor/backend/internal/auth"
	"github.com/travail/vellichor/backend/internal/crypto"
	db "github.com/travail/vellichor/backend/internal/db/sqlc"
	"github.com/travail/vellichor/backend/internal/httpmw"
)

const (
	// APITokenPrefix identifies vellichor Personal Access Tokens.
	APITokenPrefix = "vlch_"
	// apiTokenDisplayPrefixLen is the length of the non-secret prefix stored
	// for display in token lists.
	apiTokenDisplayPrefixLen = 12
	apiTokenRandomBytes      = 32
	// MaxActiveAPITokensPerUser caps active (unrevoked, unexpired) tokens per user.
	MaxActiveAPITokensPerUser = 20
	maxAPITokenNameLength     = 100
	maxAPITokenExpiryDays     = 365
)

// ErrAPITokenNotFound indicates the API token does not exist or belongs to another user.
var ErrAPITokenNotFound = errors.New("api token not found")

// APIToken represents a Personal Access Token's metadata (never its secret).
type APIToken struct {
	ID          uuid.UUID
	Name        string
	TokenPrefix string
	Scopes      []string
	ExpiresAt   *time.Time
	LastUsedAt  *time.Time
	RevokedAt   *time.Time
	CreatedAt   time.Time
}

// CreateAPITokenInput carries validated request parameters for creating a token.
type CreateAPITokenInput struct {
	Name          string
	Scopes        []string
	ExpiresInDays *int
}

// CreatedAPIToken bundles the one-time plaintext token with its stored metadata.
type CreatedAPIToken struct {
	Token    string
	APIToken APIToken
}

// APITokenRepository is the persistence interface required by APITokenService.
type APITokenRepository interface {
	WithinTx(ctx context.Context, fn func(q db.Querier) error) error
	ListAPITokensByUserID(ctx context.Context, userID uuid.UUID) ([]db.ApiToken, error)
	GetAPITokenByHash(ctx context.Context, tokenHash string) (db.ApiToken, error)
	TouchAPITokenLastUsed(ctx context.Context, id uuid.UUID) error
	RevokeAPITokenByIDAndUserID(ctx context.Context, arg db.RevokeAPITokenByIDAndUserIDParams) (int64, error)
}

// APITokenServiceOption configures optional APITokenService behavior.
type APITokenServiceOption func(*APITokenService)

// WithAPITokenClock overrides the clock used for expiry checks and creation.
func WithAPITokenClock(now func() time.Time) APITokenServiceOption {
	return func(s *APITokenService) {
		if now != nil {
			s.now = now
		}
	}
}

// APITokenService manages Personal Access Tokens and verifies bearer credentials.
type APITokenService struct {
	repo APITokenRepository
	now  func() time.Time
}

// NewAPITokenService builds an APITokenService backed by repo.
func NewAPITokenService(repo APITokenRepository, opts ...APITokenServiceOption) *APITokenService {
	s := &APITokenService{
		repo: repo,
		now:  time.Now,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s
}

// Create generates, hashes, and stores a new API token for userID. It locks the
// user row inside a transaction before enforcing MaxActiveAPITokensPerUser.
func (s *APITokenService) Create(ctx context.Context, userID uuid.UUID, input CreateAPITokenInput) (CreatedAPIToken, error) {
	name, err := validateAPITokenName(input.Name)
	if err != nil {
		return CreatedAPIToken{}, invalidInput(err.Error())
	}
	scopes, err := normalizeAPITokenScopes(input.Scopes)
	if err != nil {
		return CreatedAPIToken{}, invalidInput(err.Error())
	}

	now := s.now()
	var expiresAt pgtype.Timestamptz
	if input.ExpiresInDays != nil {
		days := *input.ExpiresInDays
		if days < 1 || days > maxAPITokenExpiryDays {
			return CreatedAPIToken{}, invalidInput(fmt.Sprintf("expiresInDays must be between 1 and %d", maxAPITokenExpiryDays))
		}
		expiresAt = pgtype.Timestamptz{
			Time:  now.Add(time.Duration(days) * 24 * time.Hour),
			Valid: true,
		}
	}

	rawToken, err := generateAPIToken()
	if err != nil {
		return CreatedAPIToken{}, err
	}
	displayPrefix := rawToken[:apiTokenDisplayPrefixLen]
	tokenHash := crypto.HashToken(rawToken)

	var created db.ApiToken
	err = s.repo.WithinTx(ctx, func(q db.Querier) error {
		if _, txErr := q.LockUserForAPITokenCreate(ctx, userID); txErr != nil {
			if errors.Is(txErr, pgx.ErrNoRows) {
				return ErrUserNotFound
			}
			return txErr
		}
		activeCount, txErr := q.CountActiveAPITokensByUserID(ctx, db.CountActiveAPITokensByUserIDParams{
			UserID:    userID,
			ExpiresAt: pgtype.Timestamptz{Time: now, Valid: true},
		})
		if txErr != nil {
			return txErr
		}
		if activeCount >= MaxActiveAPITokensPerUser {
			return conflict(fmt.Sprintf("active API token limit (%d) reached", MaxActiveAPITokensPerUser))
		}
		created, txErr = q.CreateAPIToken(ctx, db.CreateAPITokenParams{
			ID:          uuid.New(),
			UserID:      userID,
			Name:        name,
			TokenPrefix: displayPrefix,
			TokenHash:   tokenHash,
			Scopes:      scopes,
			ExpiresAt:   expiresAt,
		})
		return txErr
	})
	if err != nil {
		return CreatedAPIToken{}, err
	}

	return CreatedAPIToken{
		Token:    rawToken,
		APIToken: apiTokenFromDB(created),
	}, nil
}

// List returns all API token metadata for userID, newest first.
func (s *APITokenService) List(ctx context.Context, userID uuid.UUID) ([]APIToken, error) {
	rows, err := s.repo.ListAPITokensByUserID(ctx, userID)
	if err != nil {
		return nil, err
	}
	items := make([]APIToken, len(rows))
	for i, row := range rows {
		items[i] = apiTokenFromDB(row)
	}
	return items, nil
}

// Revoke marks a token owned by userID as revoked. Re-revoking an already
// revoked owned token succeeds idempotently.
func (s *APITokenService) Revoke(ctx context.Context, userID, tokenID uuid.UUID) error {
	affected, err := s.repo.RevokeAPITokenByIDAndUserID(ctx, db.RevokeAPITokenByIDAndUserIDParams{
		ID:     tokenID,
		UserID: userID,
	})
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrAPITokenNotFound
	}
	return nil
}

// AuthenticateAPIToken implements auth.APITokenChecker. It returns
// httpmw.ErrInsufficientScope when the token is valid but lacks requiredScope.
func (s *APITokenService) AuthenticateAPIToken(ctx context.Context, rawToken, requiredScope string) (uuid.UUID, error) {
	if !strings.HasPrefix(rawToken, APITokenPrefix) {
		return uuid.Nil, errors.New("api token: invalid format")
	}
	row, err := s.repo.GetAPITokenByHash(ctx, crypto.HashToken(rawToken))
	if err != nil {
		return uuid.Nil, errors.New("api token: invalid token")
	}
	if row.RevokedAt.Valid {
		return uuid.Nil, errors.New("api token: revoked")
	}
	if row.ExpiresAt.Valid && !row.ExpiresAt.Time.After(s.now()) {
		return uuid.Nil, errors.New("api token: expired")
	}
	if !slices.Contains(row.Scopes, requiredScope) {
		return uuid.Nil, httpmw.ErrInsufficientScope
	}
	if err := s.repo.TouchAPITokenLastUsed(ctx, row.ID); err != nil {
		slog.WarnContext(ctx, "api token: update last_used_at failed",
			"request_id", httpmw.RequestIDFromContext(ctx),
			"token_id", row.ID,
			"error", err,
		)
	}
	return row.UserID, nil
}

func generateAPIToken() (string, error) {
	b := make([]byte, apiTokenRandomBytes)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("service: generate api token: %w", err)
	}
	return APITokenPrefix + base64.RawURLEncoding.EncodeToString(b), nil
}

func validateAPITokenName(raw string) (string, error) {
	if !utf8.ValidString(raw) {
		return "", errors.New("token name must be valid UTF-8")
	}
	name := strings.TrimSpace(raw)
	length := utf8.RuneCountInString(name)
	if length == 0 || length > maxAPITokenNameLength {
		return "", fmt.Errorf("token name must be between 1 and %d characters", maxAPITokenNameLength)
	}
	for _, r := range name {
		if r <= 0x1f || (r >= 0x7f && r <= 0x9f) {
			return "", errors.New("token name must not contain control characters")
		}
	}
	return name, nil
}

func normalizeAPITokenScopes(raw []string) ([]string, error) {
	if len(raw) == 0 {
		return nil, errors.New("at least one scope is required")
	}
	seen := make(map[string]struct{}, len(raw))
	scopes := make([]string, 0, len(raw))
	for _, scope := range raw {
		switch scope {
		case auth.ScopeBookmarksRead, auth.ScopeBookmarksWrite:
		default:
			return nil, fmt.Errorf("unsupported scope %q", scope)
		}
		if _, dup := seen[scope]; dup {
			continue
		}
		seen[scope] = struct{}{}
		scopes = append(scopes, scope)
	}
	slices.Sort(scopes)
	return scopes, nil
}

func apiTokenFromDB(row db.ApiToken) APIToken {
	scopes := make([]string, len(row.Scopes))
	copy(scopes, row.Scopes)
	item := APIToken{
		ID:          row.ID,
		Name:        row.Name,
		TokenPrefix: row.TokenPrefix,
		Scopes:      scopes,
		CreatedAt:   row.CreatedAt.Time,
	}
	if row.ExpiresAt.Valid {
		t := row.ExpiresAt.Time
		item.ExpiresAt = &t
	}
	if row.LastUsedAt.Valid {
		t := row.LastUsedAt.Time
		item.LastUsedAt = &t
	}
	if row.RevokedAt.Valid {
		t := row.RevokedAt.Time
		item.RevokedAt = &t
	}
	return item
}
