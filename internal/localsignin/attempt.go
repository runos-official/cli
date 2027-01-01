package localsignin

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"strings"
)

// Attempt is what one sign-in attempt makes for itself: the PKCE verifier (RFC 7636), the
// challenge that goes with it and the state that the answer of the browser must repeat.
type Attempt struct {
	Verifier Secret
	State    Secret
	// Challenge is the S256 form of the verifier. It is no secret.
	Challenge string
}

// NewAttempt makes a verifier and a state of 32 random bytes each.
func NewAttempt() Attempt {
	verifier := randomText()
	sum := sha256.Sum256([]byte(verifier))
	return Attempt{
		Verifier:  NewSecret(verifier),
		State:     NewSecret(randomText()),
		Challenge: base64.RawURLEncoding.EncodeToString(sum[:]),
	}
}

func randomText() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b) // crypto/rand.Read does not fail
	return base64.RawURLEncoding.EncodeToString(b)
}

// Base64URL reports whether s holds from minLen to maxLen characters of the base64url alphabet,
// without padding. It is the shape of each random value of a sign-in.
func Base64URL(s string, minLen, maxLen int) bool {
	if len(s) < minLen || len(s) > maxLen {
		return false
	}
	return strings.IndexFunc(s, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_')
	}) < 0
}
