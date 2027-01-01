package cmd

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/runos-official/cli/internal/config"
	"github.com/runos-official/cli/internal/roidauth"

	"github.com/spf13/cobra"
)

func TestDecidePerson(t *testing.T) {
	const alice, bob = "p_alice", "p_bob"
	for _, test := range []struct {
		name string
		in   personCase
		over bool
		want personDecision
		// read says if the rule may read the state of the recorded sign-in.
		read bool
	}{
		{name: "no recorded sign-in", in: personCase{approver: bob}, want: personAccepted},
		{name: "no recorded sign-in at vpn up", in: personCase{approver: bob, samePersonOnly: true}, want: personAccepted},
		{name: "the same person", in: personCase{recorded: alice, approver: alice, way: wayCode}, want: personAccepted},
		{name: "vpn up refuses at a terminal", in: personCase{recorded: alice, approver: bob, samePersonOnly: true, canAnswer: true, way: wayCode}, over: true, want: personRefused},
		{name: "vpn up refuses a program", in: personCase{recorded: alice, approver: bob, samePersonOnly: true, way: wayCode}, over: true, want: personRefused},
		{name: "a person is asked", in: personCase{recorded: alice, approver: bob, canAnswer: true, way: wayCode}, over: true, want: personAsked},
		{name: "a person is asked on the local way", in: personCase{recorded: alice, approver: bob, canAnswer: true, way: wayLocal}, over: true, want: personAsked},
		{name: "a program, code way, over", in: personCase{recorded: alice, approver: bob, way: wayCode}, over: true, want: personAccepted, read: true},
		{name: "a program, code way, not over", in: personCase{recorded: alice, approver: bob, way: wayCode}, want: personRefused, read: true},
		{name: "a program, local way, over", in: personCase{recorded: alice, approver: bob, way: wayLocal}, over: true, want: personRefused},
		{name: "a program, no way named, over", in: personCase{recorded: alice, approver: bob}, over: true, want: personRefused},
	} {
		t.Run(test.name, func(t *testing.T) {
			read := false
			test.in.over = func() bool { read = true; return test.over }

			if got := decidePerson(test.in); got != test.want {
				t.Errorf("decision %d, want %d", got, test.want)
			}
			if read != test.read {
				t.Errorf("read the state of the sign-in: %t, want %t", read, test.read)
			}
		})
	}
}

func TestPersonLabel(t *testing.T) {
	long := strings.Repeat("n", 200)
	address := "bob@example.com"
	longAddress := strings.Repeat("a", 100) + "@example.com"
	for _, test := range []struct{ name, person, email, want string }{
		{name: "both", person: "Bob Example", email: address, want: "Bob Example (bob@example.com)"},
		{name: "a name alone", person: "Bob Example", want: "Bob Example"},
		{name: "an address alone", email: address, want: address},
		{name: "neither", want: "p_bob"},
		{name: "blank values", person: "  ", email: " ", want: "p_bob"},
		// A name that is long must not push the address out, because the address is what a
		// person knows another person by.
		{name: "a long name", person: long, email: address, want: strings.Repeat("n", 39) + "... (bob@example.com)"},
		{name: "a long address", person: "Bob", email: longAddress, want: "Bob (" + strings.Repeat("a", 51) + "...)"},
		{name: "two long values", person: long, email: longAddress, want: strings.Repeat("n", 14) + "... (" + strings.Repeat("a", 37) + "...)"},
		{name: "control characters", person: "Bob\x1b[31m\nExample", want: `"Bob\x1b[31m\nExample"`},
		{name: "a direction override", email: "bob\u202e@example.com", want: `"bob\u202e@example.com"`},
	} {
		t.Run(test.name, func(t *testing.T) {
			got := personLabel(test.person, test.email, "p_bob")
			if got != test.want {
				t.Errorf("label %q, want %q", got, test.want)
			}
			if n := utf8.RuneCountInString(got); n > 60 {
				t.Errorf("the label has %d characters", n)
			}
		})
	}
}

func TestAccountLabel(t *testing.T) {
	labels := map[string]string{"abc12": "Example Company", "esc12": "Bad\x1b]0;x\aName"}
	for _, test := range []struct{ id, want string }{
		{id: "abc12", want: "Example Company (abc12)"},
		{id: "esc12", want: `"Bad\x1b]0;x\aName" (esc12)`},
		{id: "zzz99", want: "zzz99"},
	} {
		if got := accountLabel(test.id, labels); got != test.want {
			t.Errorf("label of %s is %q, want %q", test.id, got, test.want)
		}
	}
}

// The accept check of the code way reads the recorded sign-in the way `runos status` does, and
// only a sign-in that is over lets a program replace it.
func TestOnlyTheCodeWayReplacesASignInThatIsOver(t *testing.T) {
	over := func(c *fakeConductor) { c.renewal = refusedRenewal }
	for _, test := range []struct {
		name     string
		way      signInWay
		state    func(c *fakeConductor)
		accepted bool
	}{
		{name: "over, renewal refused", way: wayCode, state: over, accepted: true},
		{name: "over, refused by RunOS", way: wayCode, state: func(c *fakeConductor) { c.profile = answerWith(http.StatusUnauthorized) }, accepted: true},
		{name: "still valid", way: wayCode, state: func(c *fakeConductor) { c.profile = answerWith(http.StatusOK) }},
		{name: "no network at the renewal", way: wayCode, state: func(c *fakeConductor) { c.renewal = dropConnection }},
		{name: "a server fault at the renewal", way: wayCode, state: func(c *fakeConductor) { c.renewal = answerWith(http.StatusServiceUnavailable) }},
		{name: "no network at the profile", way: wayCode, state: func(c *fakeConductor) { c.profile = dropConnection }},
		{name: "a server fault at the profile", way: wayCode, state: func(c *fakeConductor) { c.profile = answerWith(http.StatusInternalServerError) }},
		{name: "a CLI that is too old", way: wayCode, state: func(c *fakeConductor) { c.profile = answerWith(http.StatusUpgradeRequired) }},
		{name: "local way, over", way: wayLocal, state: over},
		{name: "no way named, over", state: over},
	} {
		t.Run(test.name, func(t *testing.T) {
			setStdinTerminal(t, false)
			conductor := newFakeConductor(t)
			test.state(conductor)
			writeConfig(t, conductor.server.URL, "aaaaa", true)
			cfg, err := config.Load()
			if err != nil {
				t.Fatal(err)
			}
			command := &cobra.Command{}

			err = checkAnotherPerson(command, cfg, signInOptions{}, test.way, roidauth.Identity{PersonID: "p_other"})

			if test.accepted && err != nil {
				t.Fatalf("refused: %v", err)
			}
			if !test.accepted && !errors.Is(err, errDifferentApprover) {
				t.Fatalf("error %v, want the refusal of another person", err)
			}
		})
	}
}

// A stored key in the environment says nothing about the recorded sign-in.
func TestAKeyInTheEnvironmentIsNoSignInThatIsOver(t *testing.T) {
	setStdinTerminal(t, false)
	conductor := newFakeConductor(t)
	// RunOS refuses the key, which says nothing about the sign-in that the key hides.
	conductor.profile = answerWith(http.StatusUnauthorized)
	writeConfig(t, conductor.server.URL, "aaaaa", true)
	t.Setenv("RUNOS_API_KEY", "synthetic-key")
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}

	err = checkAnotherPerson(&cobra.Command{}, cfg, signInOptions{}, wayCode, roidauth.Identity{PersonID: "p_other"})

	if !errors.Is(err, errDifferentApprover) {
		t.Fatalf("error %v, want the refusal of another person", err)
	}
}

// account switch says that the person is no member before it says that the person is another one.
func TestAccountSwitchRefusesANonMemberFirst(t *testing.T) {
	setStdinTerminal(t, false)
	conductor := newFakeConductor(t)
	writeConfig(t, conductor.server.URL, "aaaaa", true)
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}

	err = checkAnotherPerson(&cobra.Command{}, cfg, signInOptions{account: "zzzzz"}, wayCode,
		roidauth.Identity{PersonID: "p_other", Accounts: []string{"aaaaa"}})

	var refused *notAMemberError
	if !errors.As(err, &refused) {
		t.Fatalf("error %v, want the refusal for a non-member", err)
	}
}

// checkAnotherPerson runs the accept check of a sign-in, as the finish path does.
func checkAnotherPerson(cmd *cobra.Command, cfg *config.Config, opts signInOptions, way signInWay, id roidauth.Identity) error {
	accept, wait := acceptSignIn(cmd, cfg, opts, way)
	defer wait()
	return accept(context.Background(), id)
}

func refusedRenewal(w http.ResponseWriter, _ *http.Request) {
	respondJSON(w, http.StatusBadRequest, `{"error":"invalid_grant","error_description":"family revoked"}`)
}

func answerWith(status int) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { respondJSON(w, status, `{}`) }
}

// dropConnection is a network that fails: the request gets no answer.
func dropConnection(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }

func setStdinTerminal(t *testing.T, terminal bool) {
	setForeground(t, terminal)
	t.Helper()
	previous := stdinIsTerminal
	stdinIsTerminal = func() bool { return terminal }
	t.Cleanup(func() { stdinIsTerminal = previous })
}
