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

	state, err := s.Issue()
	if err != nil {
		t.Fatalf("Issue() error = %v", err)
	}
	if err := s.Verify(state); err != nil {
		t.Errorf("Verify() error = %v, want nil", err)
	}
}

func TestStateSigner_StatesAreUnique(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	s := newTestSigner("secret", &now)

	a, _ := s.Issue()
	b, _ := s.Issue()
	if a == b {
		t.Errorf("two issued states are equal: %q", a)
	}
}

func TestStateSigner_Expiry(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	s := newTestSigner("secret", &now)
	state, _ := s.Issue()

	now = now.Add(StateTTL - time.Second)
	if err := s.Verify(state); err != nil {
		t.Errorf("Verify() just before expiry error = %v, want nil", err)
	}
	now = now.Add(time.Second)
	if err := s.Verify(state); err != ErrInvalidState {
		t.Errorf("Verify() at expiry error = %v, want ErrInvalidState", err)
	}
}

func TestStateSigner_Rejects(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	s := newTestSigner("secret", &now)
	good, _ := s.Issue()
	payload, sig, _ := strings.Cut(good, ".")

	other := newTestSigner("another-secret", &now)
	foreign, _ := other.Issue()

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
			if err := s.Verify(state); err != ErrInvalidState {
				t.Errorf("Verify(%q) error = %v, want ErrInvalidState", state, err)
			}
		})
	}
}
