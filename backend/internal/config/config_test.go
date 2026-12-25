package config

import (
	"bytes"
	"encoding/base64"
	"strings"
	"testing"

	"github.com/travail/vellichor/backend/internal/crypto"
)

// env returns a getenv backed by m.
func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func keyB64(n int) string {
	return base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{'k'}, n))
}

// validEnv returns a complete, valid environment.
func validEnv() map[string]string {
	return map[string]string{
		EnvDatabaseURL:    "postgres://u:p@localhost:5432/db",
		EnvJWTSecret:      "jwt-secret",
		EnvEmailCipherKey: keyB64(crypto.KeySize),
		EnvServerAddr:     ":9000",
		EnvStaticDir:      "/app/dist",
	}
}

func TestFromEnv_ReadsAllVariables(t *testing.T) {
	cfg, err := FromEnv(env(validEnv()))
	if err != nil {
		t.Fatalf("FromEnv() error = %v", err)
	}
	if cfg.DatabaseURL != "postgres://u:p@localhost:5432/db" {
		t.Errorf("DatabaseURL = %q", cfg.DatabaseURL)
	}
	if string(cfg.JWTSecret) != "jwt-secret" {
		t.Errorf("JWTSecret = %q, want the raw string bytes", cfg.JWTSecret)
	}
	if !bytes.Equal(cfg.EmailCipherKey, bytes.Repeat([]byte{'k'}, crypto.KeySize)) {
		t.Errorf("EmailCipherKey = %q, want the decoded key", cfg.EmailCipherKey)
	}
	if cfg.ServerAddr != ":9000" {
		t.Errorf("ServerAddr = %q, want %q", cfg.ServerAddr, ":9000")
	}
	if cfg.StaticDir != "/app/dist" {
		t.Errorf("StaticDir = %q, want %q", cfg.StaticDir, "/app/dist")
	}
}

func TestFromEnv_JWTSecretIsNotBase64Decoded(t *testing.T) {
	m := validEnv()
	m[EnvJWTSecret] = "aGVsbG8=" // valid base64 for "hello"

	cfg, err := FromEnv(env(m))
	if err != nil {
		t.Fatalf("FromEnv() error = %v", err)
	}
	if string(cfg.JWTSecret) != "aGVsbG8=" {
		t.Errorf("JWTSecret = %q, want the string kept as-is", cfg.JWTSecret)
	}
}

func TestFromEnv_ServerAddrDefaultsWhenUnset(t *testing.T) {
	m := validEnv()
	delete(m, EnvServerAddr)

	cfg, err := FromEnv(env(m))
	if err != nil {
		t.Fatalf("FromEnv() error = %v", err)
	}
	if cfg.ServerAddr != ":8080" {
		t.Errorf("ServerAddr = %q, want %q", cfg.ServerAddr, ":8080")
	}
}

func TestFromEnv_StaticDirOptional(t *testing.T) {
	m := validEnv()
	delete(m, EnvStaticDir)

	cfg, err := FromEnv(env(m))
	if err != nil {
		t.Fatalf("FromEnv() error = %v", err)
	}
	if cfg.StaticDir != "" {
		t.Errorf("StaticDir = %q, want empty", cfg.StaticDir)
	}
}

func TestFromEnv_Faults(t *testing.T) {
	tests := []struct {
		name    string
		mutate  func(m map[string]string)
		wantMsg string
	}{
		{"missing DATABASE_URL", func(m map[string]string) { delete(m, EnvDatabaseURL) }, "DATABASE_URL is required"},
		{"empty DATABASE_URL", func(m map[string]string) { m[EnvDatabaseURL] = "" }, "DATABASE_URL is required"},
		{"missing JWT_SECRET", func(m map[string]string) { delete(m, EnvJWTSecret) }, "JWT_SECRET is required"},
		{"missing EMAIL_CIPHER_KEY", func(m map[string]string) { delete(m, EnvEmailCipherKey) }, "EMAIL_CIPHER_KEY is required"},
		{"EMAIL_CIPHER_KEY not base64", func(m map[string]string) { m[EnvEmailCipherKey] = "not base64!" }, "EMAIL_CIPHER_KEY: not valid base64"},
		{"EMAIL_CIPHER_KEY 31 bytes", func(m map[string]string) { m[EnvEmailCipherKey] = keyB64(31) }, "EMAIL_CIPHER_KEY: must decode to 32 bytes, got 31"},
		{"EMAIL_CIPHER_KEY 33 bytes", func(m map[string]string) { m[EnvEmailCipherKey] = keyB64(33) }, "EMAIL_CIPHER_KEY: must decode to 32 bytes, got 33"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := validEnv()
			tt.mutate(m)

			_, err := FromEnv(env(m))
			if err == nil {
				t.Fatal("FromEnv() error = nil, want error")
			}
			if !strings.Contains(err.Error(), tt.wantMsg) {
				t.Errorf("FromEnv() error = %q, want it to contain %q", err, tt.wantMsg)
			}
		})
	}
}

func TestFromEnv_ReportsEveryFaultAtOnce(t *testing.T) {
	_, err := FromEnv(env(map[string]string{}))
	if err == nil {
		t.Fatal("FromEnv() error = nil, want error")
	}
	for _, name := range []string{EnvDatabaseURL, EnvJWTSecret, EnvEmailCipherKey} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("FromEnv() error = %q, want it to name %s", err, name)
		}
	}
}

// TestFromEnv_ErrorsDoNotLeakKey checks that a faulty EMAIL_CIPHER_KEY is
// never echoed back, not even in part. JWT_SECRET is not covered: its only
// fault is being empty, so there is no value that could reach an error.
func TestFromEnv_ErrorsDoNotLeakKey(t *testing.T) {
	tests := []struct {
		name   string
		value  string
		marker string // a part of value that must not appear in the error
	}{
		{"not base64", "not base64! super-secret-key", "super-secret-key"},
		{"wrong length", keyB64(31), keyB64(31)[:8]},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := validEnv()
			m[EnvEmailCipherKey] = tt.value

			_, err := FromEnv(env(m))
			if err == nil {
				t.Fatal("FromEnv() error = nil, want error")
			}
			if strings.Contains(err.Error(), tt.marker) {
				t.Errorf("FromEnv() error = %q, must not contain %q", err, tt.marker)
			}
		})
	}
}
