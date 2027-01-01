package localsignin

import (
	"crypto/subtle"
	"net/http"
	"net/url"
	"strings"
)

// accessDenied is the one error value that the approval page returns.
const accessDenied = "access_denied"

// Answer is what the browser brought back.
type Answer struct {
	// Denied says that the person did not approve. Code is then empty.
	Denied bool
	// Code is redeemed for the sign-in.
	Code Secret
}

func (a Answer) equal(b Answer) bool {
	return a.Denied == b.Denied && a.Code.Reveal() == b.Code.Reveal()
}

/*
readAnswer reports whether r is an answer to the attempt with this state, and what it says. The
caller has checked the Host.

The request target is compared as it came, so another path, an extra slash, a percent encoding and
an absolute target all fail. The query holds the state and one of code or error, each once, and
nothing else.
*/
func readAnswer(r *http.Request, state Secret) (Answer, bool) {
	path, query, _ := strings.Cut(r.RequestURI, "?")
	if r.Method != http.MethodGet || path != callbackPath {
		return Answer{}, false
	}
	values, err := url.ParseQuery(query)
	if err != nil || len(values) != 2 || len(values["state"]) != 1 {
		return Answer{}, false
	}
	if subtle.ConstantTimeCompare([]byte(values["state"][0]), []byte(state.Reveal())) != 1 {
		return Answer{}, false
	}
	switch code, denial := values["code"], values["error"]; {
	case len(code) == 1 && Base64URL(code[0], 16, 256):
		return Answer{Code: NewSecret(code[0])}, true
	case len(denial) == 1 && denial[0] == accessDenied:
		return Answer{Denied: true}, true
	}
	return Answer{}, false
}
