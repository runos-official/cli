/*
Package localsignin owns what one browser sign-in keeps on this computer: the return address that
the browser comes back to, the PKCE pair and the state of the attempt. It talks to no server. The
calls to the sign-in service are in internal/roidauth.
*/
package localsignin

import (
	"fmt"
	"io"
)

// hidden is what every format of a Secret gives.
const hidden = "[hidden]"

// Secret is a text that no format prints: not fmt, not a log and not JSON. The text is behind a
// pointer, because fmt does not call the methods of a value in an unexported field.
type Secret struct{ text *string }

// NewSecret keeps s.
func NewSecret(s string) Secret { return Secret{text: &s} }

// Reveal gives the text. It is for a request that must send it, and for a comparison.
func (s Secret) Reveal() string {
	if s.text == nil {
		return ""
	}
	return *s.text
}

// String gives a placeholder.
func (s Secret) String() string { return hidden }

// Format writes the placeholder for every verb.
func (s Secret) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, hidden) }

// MarshalText gives the placeholder to an encoder, JSON too.
func (s Secret) MarshalText() ([]byte, error) { return []byte(hidden), nil }
