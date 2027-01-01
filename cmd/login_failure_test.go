package cmd

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/api"
	"github.com/runos-official/cli/internal/config"
	"github.com/runos-official/cli/internal/roidauth"

	"github.com/spf13/cobra"
)

// Each failure keeps its reason and the whole of its sentence, also when the new sign-in could not
// be revoked. The sentence stays one line that fits RunOS Desktop.
func TestReportSignInFailure(t *testing.T) {
	const note = "The new sign-in could not be revoked: the identity service did not answer"
	transport := errors.New(`could not reach the RunOS identity service: request failed: Post "https://id.example.com/cli/logout": ` +
		`context deadline exceeded (Client.Timeout exceeded while awaiting headers)`)
	refused := &notAMemberError{account: "aaaaa", accounts: []string{"bbbbb", "ccccc"}}
	for _, test := range []struct {
		name, reason string
		cause        error
	}{
		{name: "another person", reason: "different_person", cause: errDifferentApprover},
		{name: "not a member", reason: "not_a_member", cause: refused},
		{name: "a changed sign-in", reason: "sign_in_changed", cause: config.ErrSignInChanged},
		{name: "a stop", reason: "cancelled", cause: roidauth.ErrSignInInterrupted},
		{name: "a refusal of the service", reason: "access_denied", cause: &roidauth.Error{Code: "access_denied"}},
		{name: "another failure", reason: "failed", cause: errors.New("synthetic failure")},
	} {
		for _, unrevoked := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, unrevoked %t", test.name, unrevoked), func(t *testing.T) {
				failure := test.cause
				if unrevoked {
					failure = &roidauth.UnrevokedError{Cause: test.cause, Revocation: transport}
				}
				var events bytes.Buffer

				err := reportSignInFailure(&cobra.Command{}, &jsonSignIn{out: &events}, failure)

				if !errors.Is(err, test.cause) {
					t.Fatalf("the error lost its cause: %v", err)
				}
				assertPlainErrorText(t, test.name, err.Error())
				if strings.Contains(err.Error(), "\n") || strings.Contains(err.Error(), note) != unrevoked {
					t.Errorf("error %q, want one line, with the failed revocation: %t", err, unrevoked)
				}
				if !strings.Contains(events.String(), `"reason":"`+test.reason+`"`) ||
					strings.Contains(events.String(), note) != unrevoked {
					t.Errorf("event %s, want reason %s", events.String(), test.reason)
				}
			})
		}
	}
}

// The version gate prints its own sentence and no other, so a failed revocation gets its own line.
func TestAFailedRevocationBesideTheVersionGateIsStillNamed(t *testing.T) {
	const note = "The new sign-in could not be revoked: the identity service answered http_503"
	command := &cobra.Command{}
	var stderr, events bytes.Buffer
	command.SetErr(&stderr)
	gate := &api.UpdateRequiredError{}

	err := reportSignInFailure(command, &jsonSignIn{out: &events}, &roidauth.UnrevokedError{
		Cause: fmt.Errorf("synthetic read: %w", gate), Revocation: &roidauth.Error{Status: 503, Code: "http_503"}})

	if err != error(gate) {
		t.Fatalf("error %v, want the refusal of the gate alone", err)
	}
	if stderr.String() != "Warning: "+note+"\n" || !strings.Contains(events.String(), note) {
		t.Errorf("stderr %q and event %s do not name the failed revocation", stderr.String(), events.String())
	}
}
