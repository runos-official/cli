package cmd

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestTheSuccessLineNamesThePersonAndTheAccount(t *testing.T) {
	answer := func(person string) string {
		return `{"access_token":"at_new","refresh_token":"rt_new","expires_in":600` + person + `}`
	}
	for _, test := range []struct{ name, person, want string }{
		{name: "name and address", person: `,"person":{"name":"Bob Example","email":"bob@example.com"}`, want: "Bob Example (bob@example.com)"},
		{name: "no person field", want: fakePerson},
		{name: "an empty person", person: `,"person":{}`, want: fakePerson},
		{name: "a null person", person: `,"person":null`, want: fakePerson},
		{name: "a person that is a string", person: `,"person":"Bob"`, want: fakePerson},
		{name: "values of a wrong type", person: `,"person":{"name":7,"email":["x"]}`, want: fakePerson},
		{name: "control characters", person: `,"person":{"name":"Bob\u001b[2J"}`, want: `"Bob\x1b[2J"`},
	} {
		for _, command := range signInCommands() {
			t.Run(command.name+", "+test.name, func(t *testing.T) {
				conductor, daemon := signInSetup(t, command, command.name == "vpn up")
				conductor.tokenAnswer = answer(test.person)
				if command.name == "account switch" {
					conductor.newMemberships = []string{"zzzzz"}
				}
				setStdinTerminal(t, false)

				run := runSignInCommand(t, command, daemon)

				if run.err != nil {
					t.Fatal(run.err)
				}
				if want := "Signed in as " + test.want + ".\n"; !strings.Contains(run.stdout, want) {
					t.Errorf("no %q in %q", want, run.stdout)
				}
				account := "Using account Account aaaaa (aaaaa)"
				switch command.name {
				case "account add":
					account = "Active account: Account aaaaa (aaaaa)\n"
				case "account switch":
					account = "Active account: Account zzzzz (zzzzz)\n"
				}
				if !strings.Contains(run.stdout, account) {
					t.Errorf("no %q in %q", account, run.stdout)
				}
			})
		}
	}
}

// The JSON result of an account change keeps its keys and holds no name.
func TestTheAccountResultDoesNotChange(t *testing.T) {
	command := signInCommands()[2]
	conductor, daemon := signInSetup(t, command, false)
	conductor.tokenAnswer = namedTokens
	setStdinTerminal(t, false)

	run := runSignInCommand(t, command, daemon, "json")

	if run.err != nil {
		t.Fatal(run.err)
	}
	var result map[string]any
	if err := json.Unmarshal([]byte(run.stdout[strings.Index(run.stdout, "{\n"):]), &result); err != nil {
		t.Fatalf("no result in %q: %v", run.stdout, err)
	}
	if result["accountId"] != "aaaaa" || len(result) != 4 {
		t.Errorf("result %v", result)
	}
}
