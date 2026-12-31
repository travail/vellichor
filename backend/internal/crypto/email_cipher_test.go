package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"io"
	"strings"
	"testing"
)

func testKey(t *testing.T) []byte {
	t.Helper()
	key := make([]byte, KeySize)
	if _, err := rand.Read(key); err != nil {
		t.Fatalf("generate test key: %v", err)
	}
	return key
}

func TestEmailCipherRoundTrip(t *testing.T) {
	c, err := NewEmailCipher(testKey(t))
	if err != nil {
		t.Fatalf("NewEmailCipher: %v", err)
	}

	const email = "user@example.com"
	for _, purpose := range []string{PurposeSignup, PurposeEmailChange} {
		t.Run(purpose, func(t *testing.T) {
			token, err := c.Encrypt(email, purpose)
			if err != nil {
				t.Fatalf("Encrypt: %v", err)
			}
			if token == "" {
				t.Fatal("Encrypt returned empty token")
			}
			if strings.ContainsAny(token, "+/=") {
				t.Errorf("token %q is not URL-safe base64", token)
			}
			raw, err := base64.RawURLEncoding.DecodeString(token)
			if err != nil {
				t.Fatalf("decode token: %v", err)
			}
			if raw[0] != tokenVersionV1 {
				t.Errorf("version byte = 0x%02x, want 0x%02x", raw[0], tokenVersionV1)
			}

			got, err := c.Decrypt(token, purpose)
			if err != nil {
				t.Fatalf("Decrypt: %v", err)
			}
			if got != email {
				t.Errorf("Decrypt = %q, want %q", got, email)
			}
		})
	}
}

func TestEmailCipherPurposeIsolation(t *testing.T) {
	c, err := NewEmailCipher(testKey(t))
	if err != nil {
		t.Fatalf("NewEmailCipher: %v", err)
	}

	signupToken, err := c.Encrypt("user@example.com", PurposeSignup)
	if err != nil {
		t.Fatalf("Encrypt signup: %v", err)
	}
	if _, err := c.Decrypt(signupToken, PurposeEmailChange); err == nil {
		t.Error("Decrypt signup token with email_change purpose should fail")
	}

	changeToken, err := c.Encrypt("user@example.com", PurposeEmailChange)
	if err != nil {
		t.Fatalf("Encrypt email_change: %v", err)
	}
	if _, err := c.Decrypt(changeToken, PurposeSignup); err == nil {
		t.Error("Decrypt email_change token with signup purpose should fail")
	}
}

func TestEmailCipherRejectsEmptyPurpose(t *testing.T) {
	c, err := NewEmailCipher(testKey(t))
	if err != nil {
		t.Fatalf("NewEmailCipher: %v", err)
	}
	if _, err := c.Encrypt("user@example.com", ""); err == nil {
		t.Error("Encrypt with empty purpose should fail")
	}
	if _, err := c.Decrypt("abc", ""); err == nil {
		t.Error("Decrypt with empty purpose should fail")
	}
}

func TestEmailCipherRejectsUnsupportedVersionAndLegacyFormat(t *testing.T) {
	key := testKey(t)
	c, err := NewEmailCipher(key)
	if err != nil {
		t.Fatalf("NewEmailCipher: %v", err)
	}

	token, err := c.Encrypt("user@example.com", PurposeSignup)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	raw[0] = 0x02
	wrongVersion := base64.RawURLEncoding.EncodeToString(raw)
	if _, err := c.Decrypt(wrongVersion, PurposeSignup); err == nil {
		t.Error("Decrypt with unsupported version byte should fail")
	}

	// Legacy format: [nonce][ciphertext+tag] with no version byte and nil AAD.
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatalf("aes.NewCipher: %v", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatalf("cipher.NewGCM: %v", err)
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		t.Fatalf("read nonce: %v", err)
	}
	legacy := base64.RawURLEncoding.EncodeToString(aead.Seal(nonce, nonce, []byte("user@example.com"), nil))
	if _, err := c.Decrypt(legacy, PurposeSignup); err == nil {
		t.Error("Decrypt of legacy token without version byte/AAD should fail")
	}
}

func TestEmailCipherDifferentKeysCannotDecrypt(t *testing.T) {
	c1, err := NewEmailCipher(testKey(t))
	if err != nil {
		t.Fatalf("NewEmailCipher: %v", err)
	}
	c2, err := NewEmailCipher(testKey(t))
	if err != nil {
		t.Fatalf("NewEmailCipher: %v", err)
	}

	token, err := c1.Encrypt("user@example.com", PurposeSignup)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	if _, err := c2.Decrypt(token, PurposeSignup); err == nil {
		t.Error("Decrypt with a different key should fail, got nil error")
	}
}

func TestEmailCipherTamperedTokenFails(t *testing.T) {
	c, err := NewEmailCipher(testKey(t))
	if err != nil {
		t.Fatalf("NewEmailCipher: %v", err)
	}
	token, err := c.Encrypt("user@example.com", PurposeSignup)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}

	tampered := []rune(token)
	mid := len(tampered) / 2
	if tampered[mid] == 'A' {
		tampered[mid] = 'B'
	} else {
		tampered[mid] = 'A'
	}

	if _, err := c.Decrypt(string(tampered), PurposeSignup); err == nil {
		t.Error("Decrypt of a tampered token should fail, got nil error")
	}
}

func TestNewEmailCipherRejectsWrongKeySize(t *testing.T) {
	if _, err := NewEmailCipher(make([]byte, 16)); err == nil {
		t.Error("NewEmailCipher with a 16-byte key should fail, got nil error")
	}
}

func TestEncryptProducesDistinctTokensForSameEmail(t *testing.T) {
	c, err := NewEmailCipher(testKey(t))
	if err != nil {
		t.Fatalf("NewEmailCipher: %v", err)
	}
	a, err := c.Encrypt("user@example.com", PurposeSignup)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	b, err := c.Encrypt("user@example.com", PurposeSignup)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	if a == b {
		t.Error("Encrypt should use a random nonce and produce distinct tokens")
	}
}

func TestEmailCipherHashEmail(t *testing.T) {
	key := testKey(t)
	c, err := NewEmailCipher(key)
	if err != nil {
		t.Fatalf("NewEmailCipher: %v", err)
	}

	// Mutating caller's key slice must not affect HashEmail.
	for i := range key {
		key[i] ^= 0xff
	}

	h1 := c.HashEmail("User@Example.COM")
	h2 := c.HashEmail("  user@example.com  ")
	if h1 != h2 {
		t.Errorf("HashEmail normalization mismatch: %q != %q", h1, h2)
	}
	if len(h1) != 64 {
		t.Errorf("HashEmail length = %d, want 64", len(h1))
	}

	other, err := NewEmailCipher(testKey(t))
	if err != nil {
		t.Fatalf("NewEmailCipher(other): %v", err)
	}
	if other.HashEmail("user@example.com") == h1 {
		t.Error("HashEmail with different key should produce a different hash")
	}
}
