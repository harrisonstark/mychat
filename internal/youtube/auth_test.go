package youtube

import (
	"crypto/sha256"
	"encoding/base64"
	"testing"
)

func TestPKCEChallenge(t *testing.T) {
	verifier, challenge, state, err := pkce()
	if err != nil {
		t.Fatal(err)
	}
	if verifier == "" || challenge == "" || state == "" || verifier == challenge {
		t.Fatalf("verifier %q challenge %q state %q", verifier, challenge, state)
	}
	sum := sha256.Sum256([]byte(verifier))
	if challenge != base64.RawURLEncoding.EncodeToString(sum[:]) {
		t.Fatal("challenge is not S256 of the verifier")
	}
}
