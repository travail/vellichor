// Package auth issues and verifies the JWTs used to authenticate requests
// (spec/openapi.yaml's cookieAuth scheme), and implements the ogen
// SecurityHandler that enforces it.
package auth

import (
	"bytes"
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

const (
	// DefaultIssuer is the default JWT iss claim.
	DefaultIssuer = "vellichor"
	// DefaultAudience is the default JWT aud claim.
	DefaultAudience = "vellichor"
	// DefaultKeyID is the default JWT header kid when JWT_KEY_ID is unset.
	DefaultKeyID = "default"
)

// Claims contains the verified identity, token version, and optional session
// family ID extracted from an access JWT.
type Claims struct {
	UserID       uuid.UUID
	TokenVersion int32
	SessionID    uuid.UUID
}

type accessClaims struct {
	jwt.RegisteredClaims
	TokenVersion int32  `json:"ver"`
	SessionID    string `json:"sid,omitempty"`
}

// TokenServiceOption configures optional TokenService settings.
type TokenServiceOption func(*TokenService)

// WithKeyID sets the kid header value used for signing new tokens.
// Empty values are ignored.
func WithKeyID(kid string) TokenServiceOption {
	return func(s *TokenService) {
		if kid != "" {
			s.activeKID = kid
		}
	}
}

// WithPreviousKeys registers verification-only HMAC keys keyed by kid.
// The map and key slices are defensively copied.
func WithPreviousKeys(keys map[string][]byte) TokenServiceOption {
	return func(s *TokenService) {
		for kid, secret := range keys {
			if kid == "" || len(secret) == 0 {
				continue
			}
			s.previousKeys[kid] = bytes.Clone(secret)
		}
	}
}

// WithIssuer overrides the JWT iss claim issued and validated by TokenService.
func WithIssuer(issuer string) TokenServiceOption {
	return func(s *TokenService) {
		if issuer != "" {
			s.issuer = issuer
		}
	}
}

// WithAudience overrides the JWT aud claim issued and validated by TokenService.
func WithAudience(audience string) TokenServiceOption {
	return func(s *TokenService) {
		if audience != "" {
			s.audience = audience
		}
	}
}

// TokenService issues and verifies HS256 JWTs identifying a user by ID and
// token version, with iss/aud validation and kid-based key rotation.
type TokenService struct {
	activeKID    string
	activeSecret []byte
	previousKeys map[string][]byte
	keys         map[string][]byte
	issuer       string
	audience     string
	ttl          time.Duration
}

// NewTokenService builds a TokenService. secret is the active HMAC signing
// key; ttl is how long issued tokens remain valid.
func NewTokenService(secret []byte, ttl time.Duration, opts ...TokenServiceOption) *TokenService {
	svc := &TokenService{
		activeKID:    DefaultKeyID,
		activeSecret: bytes.Clone(secret),
		previousKeys: make(map[string][]byte),
		keys:         make(map[string][]byte),
		issuer:       DefaultIssuer,
		audience:     DefaultAudience,
		ttl:          ttl,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(svc)
		}
	}
	for kid, key := range svc.previousKeys {
		svc.keys[kid] = key
	}
	svc.keys[svc.activeKID] = svc.activeSecret
	return svc
}

// Issue signs an access JWT for userID and tokenVersion, valid for the
// service's TTL.
func (s *TokenService) Issue(userID uuid.UUID, tokenVersion int32) (string, error) {
	return s.issue(userID, tokenVersion, uuid.Nil)
}

// IssueSession signs an access JWT bound to sessionID (refresh token family),
// valid for the service's TTL.
func (s *TokenService) IssueSession(userID uuid.UUID, tokenVersion int32, sessionID uuid.UUID) (string, error) {
	if sessionID == uuid.Nil {
		return "", errors.New("auth: session id must not be nil")
	}
	return s.issue(userID, tokenVersion, sessionID)
}

func (s *TokenService) issue(userID uuid.UUID, tokenVersion int32, sessionID uuid.UUID) (string, error) {
	if tokenVersion <= 0 {
		return "", errors.New("auth: token version must be positive")
	}
	now := time.Now()
	var sid string
	if sessionID != uuid.Nil {
		sid = sessionID.String()
	}
	claims := accessClaims{
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    s.issuer,
			Audience:  jwt.ClaimStrings{s.audience},
			Subject:   userID.String(),
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(s.ttl)),
		},
		TokenVersion: tokenVersion,
		SessionID:    sid,
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	token.Header["kid"] = s.activeKID
	return token.SignedString(s.activeSecret)
}

// Parse validates tokenString's kid, signature, algorithm, iss, aud, expiry,
// subject, and token version claims.
func (s *TokenService) Parse(tokenString string) (Claims, error) {
	claims := &accessClaims{}
	_, err := jwt.ParseWithClaims(
		tokenString,
		claims,
		func(t *jwt.Token) (any, error) {
			kid, ok := t.Header["kid"].(string)
			if !ok || kid == "" {
				return nil, errors.New("auth: missing or invalid kid header")
			}
			key, exists := s.keys[kid]
			if !exists {
				return nil, errors.New("auth: unknown kid header")
			}
			return key, nil
		},
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Name}),
		jwt.WithIssuer(s.issuer),
		jwt.WithAudience(s.audience),
		jwt.WithExpirationRequired(),
	)
	if err != nil {
		return Claims{}, fmt.Errorf("auth: parse token: %w", err)
	}

	userID, err := uuid.Parse(claims.Subject)
	if err != nil {
		return Claims{}, fmt.Errorf("auth: invalid subject claim: %w", err)
	}
	if claims.TokenVersion <= 0 {
		return Claims{}, errors.New("auth: invalid token version claim")
	}
	var sessionID uuid.UUID
	if claims.SessionID != "" {
		sessionID, err = uuid.Parse(claims.SessionID)
		if err != nil || sessionID == uuid.Nil {
			return Claims{}, fmt.Errorf("auth: invalid session id claim: %w", err)
		}
	}
	return Claims{
		UserID:       userID,
		TokenVersion: claims.TokenVersion,
		SessionID:    sessionID,
	}, nil
}
