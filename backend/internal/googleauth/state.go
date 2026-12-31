// Package googleauth holds the pieces of Google sign-in that talk to, or are
// shaped by, the outside world: the OAuth2 state parameter and the Provider
// that exchanges an authorization code for the user's Google profile.
package googleauth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"time"
)

// StateTTL is how long an issued state stays valid.
const StateTTL = 10 * time.Minute

// stateKeyLabel separates the state signing key from every other use of the
// secret it is derived from.
const stateKeyLabel = "vellichor/google-oauth-state/v1"

const nonceSize = 16

// ErrInvalidState is returned by StateSigner.Verify for a state that is
// malformed, forged, or expired. The three cases are not told apart.
var ErrInvalidState = errors.New("googleauth: invalid state")

// StateSigner issues and verifies stateless, HMAC-signed OAuth2 state values.
//
// A state is base64url(nonce || expiry) "." base64url(HMAC-SHA256). On its own,
// Verify proves only that the server issued the state and that it has not
// expired. Replay prevention is enforced by AuthService storing and consuming
// the nonce hash in the oauth_states table, and browser binding (Login CSRF
// protection) is enforced by the handler storing the nonce in a short-lived
// HttpOnly SameSite=Lax cookie and comparing it in constant time on callback.
// The front end also keeps a per-tab state check as defense in depth.
type StateSigner struct {
	key []byte
	ttl time.Duration
	now func() time.Time
}

// NewStateSigner derives the signing key from secret and returns a signer
// whose states live for StateTTL.
func NewStateSigner(secret []byte) *StateSigner {
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(stateKeyLabel))
	return &StateSigner{key: mac.Sum(nil), ttl: StateTTL, now: time.Now}
}

// Issue returns a fresh state and its base64url-encoded nonce.
func (s *StateSigner) Issue() (state string, nonce string, err error) {
	payload := make([]byte, nonceSize+8)
	if _, err := rand.Read(payload[:nonceSize]); err != nil {
		return "", "", fmt.Errorf("googleauth: read nonce: %w", err)
	}
	binary.BigEndian.PutUint64(payload[nonceSize:], uint64(s.now().Add(s.ttl).Unix()))

	enc := base64.RawURLEncoding
	return enc.EncodeToString(payload) + "." + enc.EncodeToString(s.sign(payload)), enc.EncodeToString(payload[:nonceSize]), nil
}

// Verify reports whether state was issued by a signer with the same secret and
// has not expired, returning its base64url-encoded nonce on success.
func (s *StateSigner) Verify(state string) (string, error) {
	payloadPart, sigPart, ok := strings.Cut(state, ".")
	if !ok {
		return "", ErrInvalidState
	}
	enc := base64.RawURLEncoding
	payload, err := enc.DecodeString(payloadPart)
	if err != nil || len(payload) != nonceSize+8 {
		return "", ErrInvalidState
	}
	sig, err := enc.DecodeString(sigPart)
	if err != nil || !hmac.Equal(sig, s.sign(payload)) {
		return "", ErrInvalidState
	}
	expiry := int64(binary.BigEndian.Uint64(payload[nonceSize:]))
	if !s.now().Before(time.Unix(expiry, 0)) {
		return "", ErrInvalidState
	}
	return enc.EncodeToString(payload[:nonceSize]), nil
}

func (s *StateSigner) sign(payload []byte) []byte {
	mac := hmac.New(sha256.New, s.key)
	mac.Write(payload)
	return mac.Sum(nil)
}
