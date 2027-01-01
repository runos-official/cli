package localsignin

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"testing"
)

func TestAnAttemptHasItsOwnVerifierAndState(t *testing.T) {
	first, second := NewAttempt(), NewAttempt()
	for name, value := range map[string]string{"verifier": first.Verifier.Reveal(), "state": first.State.Reveal()} {
		if !Base64URL(value, 43, 43) {
			t.Errorf("the %s is not 43 base64url characters: %d characters", name, len(value))
		}
	}
	if first.Verifier.Reveal() == first.State.Reveal() || first.Verifier.Reveal() == second.Verifier.Reveal() ||
		first.State.Reveal() == second.State.Reveal() {
		t.Error("two values are equal")
	}
	sum := sha256.Sum256([]byte(first.Verifier.Reveal()))
	if want := base64.RawURLEncoding.EncodeToString(sum[:]); first.Challenge != want {
		t.Errorf("challenge %q, want the S256 of the verifier", first.Challenge)
	}
}

func TestBase64URL(t *testing.T) {
	for _, tt := range []struct {
		s    string
		want bool
	}{
		{"abcd", true}, {"AZaz09-_", true}, {"abc", false}, {"abcdefghi", false},
		{"ab=d", false}, {"ab+d", false}, {"ab/d", false}, {"ab d", false}, {"ab\u00e9", false}, {"", false},
	} {
		if got := Base64URL(tt.s, 4, 8); got != tt.want {
			t.Errorf("Base64URL(%q) = %v", tt.s, got)
		}
	}
}

// printed gives value in each form that a log line or an error text can take.
func printed(t *testing.T, value any) string {
	t.Helper()
	var out strings.Builder
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%X", "%d"} {
		fmt.Fprintf(&out, verb+"\n", value)
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("json: %v", err)
	}
	out.Write(encoded)
	var logged bytes.Buffer
	slog.New(slog.NewTextHandler(&logged, nil)).Info("x", "value", value)
	slog.New(slog.NewJSONHandler(&logged, nil)).Info("x", "value", value)
	out.Write(logged.Bytes())
	return out.String()
}

func holdsNone(t *testing.T, where, text string, markers ...string) {
	t.Helper()
	for _, marker := range markers {
		for _, form := range []string{marker, hex.EncodeToString([]byte(marker)), strings.ToUpper(hex.EncodeToString([]byte(marker))),
			base64.StdEncoding.EncodeToString([]byte(marker))} {
			if strings.Contains(text, form) {
				t.Errorf("%s holds a secret:\n%s", where, text)
				return
			}
		}
	}
}

func TestNoFormattedValueHoldsASecret(t *testing.T) {
	const verifier, state, code = "marker-verifier-0000000000000000000000000000", "marker-state-0000000000000000000000000000000", "marker-code-00000000000000000000000000000000"
	var logged bytes.Buffer
	log.SetOutput(&logged)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })

	attempt := Attempt{Verifier: NewSecret(verifier), State: NewSecret(state), Challenge: "challenge"}
	l, err := listen(attempt.State, quick)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	// Each of these makes the server of the standard library look at the request.
	send(t, l, "GET", callbackPath+"?code="+code+";&state="+state, l.host)
	send(t, l, "GET", callbackPath+"?code="+code+"&state="+state, "localhost")
	send(t, l, "GET", "/other?code="+code+"&state="+state, l.host)
	if res, _ := send(t, l, "GET", callbackPath+"?code="+code+"&state="+state, l.host); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("status %d", res.StatusCode)
	}
	answer := waitFor(t, l)
	// fmt reads the server of a listener too, so no request may be on its way. Shutdown alone does not
	// wait for each connection: the close of the listener can take one off the list while it still ends.
	noGoroutine(t, "http.(*conn).serve")
	if err := l.srv.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	<-l.done
	l.answered() // takes the lock after the goroutine of the server left it

	type exported struct {
		Secret   Secret
		Pointer  *Secret
		Attempt  Attempt
		Answer   Answer
		Listener *Listener
	}
	type unexported struct {
		secret   Secret
		attempt  Attempt
		answer   Answer
		listener *Listener
	}
	secret := attempt.Verifier
	for name, value := range map[string]any{
		"Secret": secret, "*Secret": &secret, "Attempt": attempt, "*Attempt": &attempt,
		"Answer": answer, "*Answer": &answer, "Listener": l, "Outcome": Failed,
		"exported fields":   exported{secret, &secret, attempt, answer, l},
		"unexported fields": unexported{secret, attempt, answer, l},
		"a slice":           []Secret{secret, attempt.State, answer.Code},
		"a map":             map[string]Attempt{"a": attempt},
	} {
		holdsNone(t, name, printed(t, value), verifier, state, code)
	}
	if got := fmt.Sprint(secret); got != "[hidden]" {
		t.Errorf("a secret prints as %q", got)
	}

	unanswered, err := listen(attempt.State, quick)
	if err != nil {
		t.Fatal(err)
	}
	unanswered.Close()
	_, closedErr := unanswered.Wait(context.Background())
	holdsNone(t, "an error", fmt.Sprint(closedErr), verifier, state, code)
	holdsNone(t, "the log of the server", logged.String(), verifier, state, code)
}
