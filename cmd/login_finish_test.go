package cmd

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/auth"
	"github.com/runos-official/cli/internal/config"
)

// newTokens is the answer of a sign-in whose tokens differ from those of the recorded one, so a
// test sees which of the two the CLI ended.
const newTokens = `{"access_token":"at_new","refresh_token":"rt_new","expires_in":600}`

// savedRecord returns the bytes of the saved config.
func savedRecord(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(os.Getenv("HOME"), ".runos", "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// recordedSignInWorks reports whether the sign-in of the saved record still gives a token.
func recordedSignInWorks(t *testing.T) {
	t.Helper()
	cfg, err := config.LoadLocal()
	if err != nil {
		t.Fatal(err)
	}
	session, err := auth.RoidSession(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := session.Bearer(); err != nil {
		t.Errorf("the recorded sign-in does not work: %v", err)
	}
}

// refusedCommands are the sign-ins that today's checks refuse after roid issued the credential.
func refusedCommands() []struct {
	signInCommand
	reason  string
	refusal func(c *fakeConductor)
} {
	commands := signInCommands()
	return []struct {
		signInCommand
		reason  string
		refusal func(c *fakeConductor)
	}{
		{commands[1], "different_person", func(c *fakeConductor) { c.signInPerson = "p_other" }},
		// The person who approves is a member of the first account alone.
		{commands[3], "not_a_member", func(*fakeConductor) {}},
	}
}

// A sign-in that the command refuses is ended at once, and what was stored stays as it was.
func TestARefusedSignInIsRevokedAndChangesNothing(t *testing.T) {
	for _, test := range refusedCommands() {
		for _, mode := range []struct {
			name  string
			flags []string
		}{{"text", nil}, {"json", []string{"json"}}} {
			t.Run(test.name+" "+mode.name, func(t *testing.T) {
				conductor, daemon := signInSetup(t, test.signInCommand, true)
				conductor.tokenAnswer = newTokens
				test.refusal(conductor)
				before := savedRecord(t)

				run := runSignInCommand(t, test.signInCommand, daemon, mode.flags...)

				if run.err == nil {
					t.Fatal("the sign-in was accepted")
				}
				if got := conductor.revokedTokens(); !slices.Equal(got, []string{"rt_new"}) {
					t.Errorf("revoked %v, want the new sign-in alone", got)
				}
				if savedRecord(t) != before {
					t.Error("a refused sign-in changed the saved record")
				}
				recordedSignInWorks(t)
			})
		}
	}
}

func TestAFailedRevocationIsNamedOnTheLineOfTheRefusal(t *testing.T) {
	for _, test := range refusedCommands() {
		t.Run(test.name, func(t *testing.T) {
			conductor, daemon := signInSetup(t, test.signInCommand, true)
			conductor.tokenAnswer, conductor.logoutStatus = newTokens, http.StatusServiceUnavailable
			test.refusal(conductor)

			flags := []string{"json"}
			run := runSignInCommand(t, test.signInCommand, daemon, flags...)

			if run.err == nil {
				t.Fatal("the sign-in was accepted")
			}
			const sentence = "The new sign-in could not be revoked: the identity service answered http_503"
			text := run.err.Error()
			// `vpn up` puts its hint in a paragraph of its own, after the line of the error.
			line, _, _ := strings.Cut(text, "\n")
			if !strings.Contains(line, "Nothing was changed") || !strings.Contains(line, sentence) {
				t.Errorf("the line of the error does not name the failed revocation: %q", text)
			}
			events := run.stdout + run.stderr
			// `account switch` reports in text, so only the event stream of vpn up has the reason.
			if test.name == "vpn up" && (!strings.Contains(events, `"reason":"`+test.reason+`"`) || !strings.Contains(events, sentence)) {
				t.Errorf("the event does not carry the refusal and the failed revocation: %s", events)
			}
			var refused *notAMemberError
			if test.reason == "not_a_member" && !errors.As(run.err, &refused) {
				t.Errorf("the refusal lost its cause: %v", run.err)
			}
		})
	}
}
