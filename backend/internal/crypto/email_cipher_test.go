package crypto

import (
	"crypto/rand"
	"strings"
	"testing"
)

func testKey(t *testing.T) []byte {
	t.Helper()
	key := make([]byte, keySize)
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
	token, err := c.Encrypt(email)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	if token == "" {
		t.Fatal("Encrypt returned empty token")
	}
	if strings.ContainsAny(token, "+/=") {
		t.Errorf("token %q is not URL-safe base64", token)
	}

	got, err := c.Decrypt(token)
	if err != nil {
		t.Fatalf("Decrypt: %v", err)
	}
	if got != email {
		t.Errorf("Decrypt = %q, want %q", got, email)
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

	token, err := c1.Encrypt("user@example.com")
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	if _, err := c2.Decrypt(token); err == nil {
		t.Error("Decrypt with a different key should fail, got nil error")
	}
}

func TestEmailCipherTamperedTokenFails(t *testing.T) {
	c, err := NewEmailCipher(testKey(t))
	if err != nil {
		t.Fatalf("NewEmailCipher: %v", err)
	}
	token, err := c.Encrypt("user@example.com")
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

	if _, err := c.Decrypt(string(tampered)); err == nil {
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
	a, err := c.Encrypt("user@example.com")
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	b, err := c.Encrypt("user@example.com")
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	if a == b {
		t.Error("Encrypt should use a random nonce and produce distinct tokens")
	}
}
