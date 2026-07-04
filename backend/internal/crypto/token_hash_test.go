package crypto

import "testing"

func TestHashTokenIsDeterministic(t *testing.T) {
	const token = "some-token-value"
	first := HashToken(token)
	second := HashToken(token)
	if first != second {
		t.Error("HashToken should be deterministic for the same input")
	}
}

func TestHashTokenDiffersForDifferentInput(t *testing.T) {
	if HashToken("token-a") == HashToken("token-b") {
		t.Error("HashToken should differ for different inputs")
	}
}

func TestHashTokenIsHexSHA256(t *testing.T) {
	const wantLen = 64 // hex-encoded SHA-256
	if got := len(HashToken("token")); got != wantLen {
		t.Errorf("HashToken length = %d, want %d", got, wantLen)
	}
}
