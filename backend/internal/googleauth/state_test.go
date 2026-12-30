package googleauth

import (
	"strings"
	"testing"
	"time"
)

func newTestSigner(secret string, now *time.Time) *StateSigner {
	s := NewStateSigner([]byte(secret))
	s.now = func() time.Time { return *now }
	return s
}

// differentFirstChar returns s with its first character replaced by a
// different one, so a "tampered" value can never equal the original.
func differentFirstChar(s string) string {
	if s[0] == 'A' {
		return "B" + s[1:]
	}
	return "A" + s[1:]
}

func TestStateSigner_IssuedStateVerifies(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	s := newTestSigner("secret", &now)

	state, nonce, err := s.Issue()
	if err != nil {
		t.Fatalf("Issue() error = %v", err)
	}
	if nonce == "" {
		t.Fatal("Issue() returned empty nonce")
	}
	gotNonce, err := s.Verify(state)
	if err != nil {
		t.Errorf("Verify() error = %v, want nil", err)
	}
	if gotNonce != nonce {
		t.Errorf("Verify() nonce = %q, want %q", gotNonce, nonce)
	}
}

func TestStateSigner_StatesAreUnique(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	s := newTestSigner("secret", &now)

	a, _, _ := s.Issue()
	b, _, _ := s.Issue()
	if a == b {
		t.Errorf("two issued states are equal: %q", a)
	}
}

func TestStateSigner_Expiry(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	s := newTestSigner("secret", &now)
	state, _, _ := s.Issue()

	now = now.Add(StateTTL - time.Second)
	if _, err := s.Verify(state); err != nil {
		t.Errorf("Verify() just before expiry error = %v, want nil", err)
	}
	now = now.Add(time.Second)
	if _, err := s.Verify(state); err != ErrInvalidState {
		t.Errorf("Verify() at expiry error = %v, want ErrInvalidState", err)
	}
}

func TestStateSigner_Rejects(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	s := newTestSigner("secret", &now)
	good, _, _ := s.Issue()
	payload, sig, _ := strings.Cut(good, ".")

	other := newTestSigner("another-secret", &now)
	foreign, _, _ := other.Issue()

	tests := map[string]string{
		"empty":             "",
		"no separator":      payload,
		"empty signature":   payload + ".",
		"empty payload":     "." + sig,
		"not base64":        "!!!.!!!",
		"tampered payload":  differentFirstChar(payload) + "." + sig,
		"tampered sig":      payload + "." + differentFirstChar(sig),
		"swapped halves":    sig + "." + payload,
		"different secret":  foreign,
		"extra separator":   good + ".x",
		"truncated payload": payload[:len(payload)-4] + "." + sig,
	}
	for name, state := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := s.Verify(state); err != ErrInvalidState {
				t.Errorf("Verify(%q) error = %v, want ErrInvalidState", state, err)
			}
		})
	}
}
