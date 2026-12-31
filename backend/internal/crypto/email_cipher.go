// Package crypto encrypts email addresses into verification tokens, derives
// keyed email hashes for deduplication, and hashes tokens for storage.
package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"
)

// KeySize is the AES-256 key length, in bytes, that NewEmailCipher requires.
const KeySize = 32

const (
	tokenVersionV1 byte = 0x01

	// PurposeSignup binds an encrypted email token to signup verification.
	PurposeSignup = "signup"
	// PurposeEmailChange binds an encrypted email token to email change confirmation.
	PurposeEmailChange = "email_change"

	emailHashKeyLabel    = "vellichor:email-hash:v1:key"
	emailHashValuePrefix = "vellichor:email-hash:v1:"
)

// EmailCipher encrypts and decrypts email addresses embedded in verification
// tokens using AES-256-GCM with a version byte and purpose AAD, and derives
// keyed deterministic hashes of normalized emails.
type EmailCipher struct {
	aead    cipher.AEAD
	hashKey []byte
}

// NewEmailCipher builds an EmailCipher from a 32-byte AES-256 key.
// A separate HMAC-SHA256 subkey is derived for HashEmail so hashing and
// encryption remain domain-separated and callers mutating key afterward
// cannot affect the cipher.
func NewEmailCipher(key []byte) (*EmailCipher, error) {
	if len(key) != KeySize {
		return nil, fmt.Errorf("crypto: key must be %d bytes, got %d", KeySize, len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("crypto: new cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("crypto: new gcm: %w", err)
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(emailHashKeyLabel))
	hashKey := mac.Sum(nil)

	return &EmailCipher{
		aead:    aead,
		hashKey: hashKey,
	}, nil
}

// Encrypt returns a URL-safe v1 token string that embeds email, encrypted with
// AES-256-GCM and bound to purpose via AAD.
func (c *EmailCipher) Encrypt(email, purpose string) (string, error) {
	if purpose == "" {
		return "", errors.New("crypto: purpose must not be empty")
	}
	nonce := make([]byte, c.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("crypto: read nonce: %w", err)
	}
	prefix := make([]byte, 1+len(nonce))
	prefix[0] = tokenVersionV1
	copy(prefix[1:], nonce)

	sealed := c.aead.Seal(prefix, nonce, []byte(email), []byte(purpose))
	return base64.RawURLEncoding.EncodeToString(sealed), nil
}

// Decrypt recovers the email address embedded in a v1 token produced by
// Encrypt for the same purpose.
func (c *EmailCipher) Decrypt(token, purpose string) (string, error) {
	if purpose == "" {
		return "", errors.New("crypto: purpose must not be empty")
	}
	sealed, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return "", fmt.Errorf("crypto: decode token: %w", err)
	}
	nonceSize := c.aead.NonceSize()
	if len(sealed) < 1+nonceSize {
		return "", errors.New("crypto: token too short")
	}
	if sealed[0] != tokenVersionV1 {
		return "", fmt.Errorf("crypto: unsupported token version %d", sealed[0])
	}
	nonce, ciphertext := sealed[1:1+nonceSize], sealed[1+nonceSize:]
	plaintext, err := c.aead.Open(nil, nonce, ciphertext, []byte(purpose))
	if err != nil {
		return "", fmt.Errorf("crypto: decrypt token: %w", err)
	}
	return string(plaintext), nil
}

// HashEmail returns a deterministic, domain-separated HMAC-SHA256 hex digest
// of the normalized email address (trimmed and lowercased).
func (c *EmailCipher) HashEmail(email string) string {
	normalized := strings.ToLower(strings.TrimSpace(email))
	mac := hmac.New(sha256.New, c.hashKey)
	mac.Write([]byte(emailHashValuePrefix))
	mac.Write([]byte(normalized))
	return hex.EncodeToString(mac.Sum(nil))
}
