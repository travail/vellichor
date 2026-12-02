// Package crypto encrypts email addresses into signup verification tokens
// and hashes those tokens for storage.
package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"io"
)

// KeySize is the AES-256 key length, in bytes, that NewEmailCipher requires.
const KeySize = 32

// EmailCipher encrypts and decrypts email addresses embedded in signup
// verification tokens using AES-256-GCM.
type EmailCipher struct {
	aead cipher.AEAD
}

// NewEmailCipher builds an EmailCipher from a 32-byte AES-256 key.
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
	return &EmailCipher{aead: aead}, nil
}

// Encrypt returns a URL-safe token string that embeds the given email
// address, encrypted with AES-256-GCM.
func (c *EmailCipher) Encrypt(email string) (string, error) {
	nonce := make([]byte, c.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("crypto: read nonce: %w", err)
	}
	sealed := c.aead.Seal(nonce, nonce, []byte(email), nil)
	return base64.RawURLEncoding.EncodeToString(sealed), nil
}

// Decrypt recovers the email address embedded in a token produced by Encrypt.
func (c *EmailCipher) Decrypt(token string) (string, error) {
	sealed, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return "", fmt.Errorf("crypto: decode token: %w", err)
	}
	nonceSize := c.aead.NonceSize()
	if len(sealed) < nonceSize {
		return "", fmt.Errorf("crypto: token too short")
	}
	nonce, ciphertext := sealed[:nonceSize], sealed[nonceSize:]
	plaintext, err := c.aead.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return "", fmt.Errorf("crypto: decrypt token: %w", err)
	}
	return string(plaintext), nil
}
