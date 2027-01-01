package cmd

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"github.com/runos-official/cli/internal/config"

	"github.com/spf13/cobra"
)

// namedTokens is newTokens with the names of the person who approved, as roid sends them.
const namedTokens = `{"access_token":"at_new","refresh_token":"rt_new","expires_in":600,` +
	`"person":{"name":"Bob Example","email":"bob@example.com"}}`

// askingCommands are the sign-ins that ask before another person replaces a sign-in.
func askingCommands() []signInCommand {
	commands := signInCommands()
	return []signInCommand{commands[0], commands[2], commands[3]}
}

// anotherPersonSetup is a recorded sign-in of Alice, and an approval by Bob.
func anotherPersonSetup(t *testing.T, sc signInCommand) (*fakeConductor, *fakeDaemon) {
	t.Helper()
	conductor, daemon := signInSetup(t, sc, true)
	conductor.tokenAnswer, conductor.signInPerson = namedTokens, "p_other"
	// The recorded person is no member of the account that account switch asks for.
	conductor.newMemberships = []string{"aaaaa", "zzzzz"}
	changeConfig(t, func(cfg map[string]any) {
		record := cfg["roid"].(map[string]any)
		record["name"], record["email"] = "Alice Example", "alice@example.com"
	})
	return conductor, daemon
}

// typed is the keyboard of a test: it gives its text when the CLI first reads, after before ran.
type typed struct {
	before func()
	text   string
	once   sync.Once
	rest   io.Reader
}

func (k *typed) Read(p []byte) (int, error) {
	k.once.Do(func() {
		if k.before != nil {
			k.before()
		}
		k.rest = strings.NewReader(k.text)
	})
	return k.rest.Read(p)
}

// typeAtTerminal makes stdin a terminal at which keyboard types.
func typeAtTerminal(t *testing.T, keyboard *typed) {
	t.Helper()
	setStdinTerminal(t, true)
	lines := newLineReader(keyboard, func() {})
	previous := terminalLines
	terminalLines = func() *lineReader { return lines }
	t.Cleanup(func() { terminalLines = previous })
}

// storedSignIn returns the bytes of the config and of the credential file.
func storedSignIn(t *testing.T) (record, credentials string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(os.Getenv("HOME"), ".runos", "roid-credentials.enc"))
	if err != nil {
		t.Fatal(err)
	}
	return savedRecord(t), string(data)
}

const question = `This CLI is signed in as Alice Example (alice@example.com).
Bob Example (bob@example.com) approved this sign-in.
Replace the sign-in of Alice Example (alice@example.com)? [y/N] `

func TestNoAnswerKeepsTheSignInOfBefore(t *testing.T) {
	for _, command := range askingCommands() {
		for _, answer := range []struct{ name, text string }{
			{name: "No", text: "n\n"},
			{name: "an empty line", text: "\n"},
			{name: "another word", text: "yeah\n"},
			{name: "the end of input"},
			{name: "the end of input after a y", text: "y"},
		} {
			t.Run(command.name+", "+answer.name, func(t *testing.T) {
				conductor, daemon := anotherPersonSetup(t, command)
				record := savedRecord(t)
				var credentials string
				typeAtTerminal(t, &typed{text: answer.text, before: func() { _, credentials = storedSignIn(t) }})

				run := runSignInCommand(t, command, daemon)

				if run.err == nil || run.err.Error() != "Sign-in cancelled. Nothing was changed" {
					t.Fatalf("error %v, want the cancelled sign-in", run.err)
				}
				if got := strings.Count(run.stderr, question); got != 1 {
					t.Errorf("asked %d times, want once: %q", got, run.stderr)
				}
				nowRecord, nowCredentials := storedSignIn(t)
				if nowRecord != record || nowCredentials != credentials {
					t.Error("the stored sign-in changed")
				}
				if got := conductor.revokedTokens(); !slices.Equal(got, []string{"rt_new"}) {
					t.Errorf("revoked %v, want the new sign-in alone", got)
				}
				recordedSignInWorks(t)
			})
		}
	}
}

func TestACancelledQuestionReportsTheReason(t *testing.T) {
	command := signInCommands()[0]
	conductor, daemon := anotherPersonSetup(t, command)
	conductor.logoutStatus = http.StatusServiceUnavailable
	typeAtTerminal(t, &typed{text: "n\n"})

	run := runSignInCommand(t, command, daemon)

	if run.err == nil || !strings.Contains(run.err.Error(), "could not be revoked") {
		t.Fatalf("error %v, want the failed revocation named", run.err)
	}
	var events strings.Builder
	_ = reportSignInFailure(&cobra.Command{}, &jsonSignIn{out: &events}, errSignInDeclined)
	if !strings.Contains(events.String(), `"reason":"cancelled"`) {
		t.Errorf("events %q, want the reason cancelled", events.String())
	}
}

func TestYesReplacesTheSignIn(t *testing.T) {
	for _, command := range askingCommands() {
		for _, answer := range []string{"y\n", "Yes \n"} {
			t.Run(command.name+", "+strings.TrimSpace(answer), func(t *testing.T) {
				conductor, daemon := anotherPersonSetup(t, command)
				typeAtTerminal(t, &typed{text: answer})

				run := runSignInCommand(t, command, daemon)

				if run.err != nil {
					t.Fatal(run.err)
				}
				record := readConfig(t)["roid"].(map[string]any)
				if record["person_id"] != "p_other" || record["name"] != "Bob Example" || record["email"] != "bob@example.com" {
					t.Errorf("record %v, want the sign-in of Bob with the names", record)
				}
				// The replaced sign-in is retired, and the new one stays.
				if got := conductor.revokedTokens(); !slices.Equal(got, []string{"rt_fixture"}) {
					t.Errorf("revoked %v, want the replaced sign-in alone", got)
				}
				if !strings.Contains(run.stdout, "Signed in as Bob Example (bob@example.com).") {
					t.Errorf("no success line with the person: %q", run.stdout)
				}
			})
		}
	}
}

func TestAProgramIsRefusedWithoutAQuestion(t *testing.T) {
	long := strings.Repeat("n", 500)
	answer := fmt.Sprintf(`{"access_token":"at_new","refresh_token":"rt_new","expires_in":600,"person":{"name":%q,"email":%q}}`,
		long, long+"@example.com")
	for _, command := range askingCommands() {
		for _, mode := range []struct {
			name     string
			terminal bool
			flags    []string
		}{
			{name: "json at a terminal", terminal: true, flags: []string{"json"}},
			{name: "no terminal"},
		} {
			for _, unrevoked := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s, %s, unrevoked %t", command.name, mode.name, unrevoked), func(t *testing.T) {
					conductor, daemon := anotherPersonSetup(t, command)
					conductor.tokenAnswer = answer
					if unrevoked {
						conductor.logoutStatus = http.StatusServiceUnavailable
					}
					changeConfig(t, func(cfg map[string]any) {
						record := cfg["roid"].(map[string]any)
						record["name"], record["email"] = long, long+"@example.org"
					})
					typeAtTerminal(t, &typed{before: func() { t.Error("the CLI read stdin") }, text: "y\n"})
					setStdinTerminal(t, mode.terminal)
					record := savedRecord(t)

					run := runSignInCommand(t, command, daemon, mode.flags...)

					if !errors.Is(run.err, errDifferentApprover) {
						t.Fatalf("error %v, want the refusal of another person", run.err)
					}
					text := run.err.Error()
					if strings.Contains(text, "\n") || utf8.RuneCountInString(text) > 300 || !strings.Contains(text, "'runos logout'") {
						t.Errorf("error of %d characters: %q", utf8.RuneCountInString(text), text)
					}
					if strings.Contains(run.stderr, "[y/N]") {
						t.Errorf("a program was asked: %q", run.stderr)
					}
					if command.name == "login" && len(mode.flags) > 0 && !strings.Contains(run.stdout, `"reason":"different_person"`) {
						t.Errorf("events %q, want the reason different_person", run.stdout)
					}
					if savedRecord(t) != record {
						t.Error("the saved record changed")
					}
					if got := conductor.revokedTokens(); !slices.Equal(got, []string{"rt_new"}) {
						t.Errorf("revoked %v, want the new sign-in alone", got)
					}
				})
			}
		}
	}
}

// A sign-in that is over does not stop the sign-in of another person on the code way, so a program
// that has no way to sign out can still go on.
func TestAProgramReplacesASignInThatIsOver(t *testing.T) {
	command := signInCommands()[0]
	conductor, daemon := anotherPersonSetup(t, command)
	conductor.renewal = refusedRenewal
	setStdinTerminal(t, false)

	run := runSignInCommand(t, command, daemon, "json")

	if run.err != nil {
		t.Fatal(run.err)
	}
	if got := readConfig(t)["roid"].(map[string]any)["person_id"]; got != "p_other" {
		t.Errorf("recorded person %v, want the new one", got)
	}
	if strings.Contains(run.stderr, "[y/N]") {
		t.Errorf("a program was asked: %q", run.stderr)
	}
}

func TestVPNUpRefusesAnotherPersonInEveryMode(t *testing.T) {
	command := signInCommands()[1]
	for _, over := range []bool{false, true} {
		for _, terminal := range []bool{false, true} {
			for _, mode := range []struct {
				name  string
				flags []string
			}{{name: "text"}, {name: "json", flags: []string{"json"}}} {
				t.Run(fmt.Sprintf("%s, terminal %t, over %t", mode.name, terminal, over), func(t *testing.T) {
					conductor, daemon := anotherPersonSetup(t, command)
					if over {
						conductor.profile = answerWith(http.StatusUnauthorized)
					}
					typeAtTerminal(t, &typed{before: func() { t.Error("the CLI read stdin") }, text: "y\n"})
					setStdinTerminal(t, terminal)
					record := savedRecord(t)

					run := runSignInCommand(t, command, daemon, mode.flags...)

					if !errors.Is(run.err, errDifferentApprover) {
						t.Fatalf("error %v, want the refusal of another person", run.err)
					}
					line, _, _ := strings.Cut(run.err.Error(), "\n")
					for _, want := range []string{"Bob Example (bob@example.com) approved", "Approve as Alice Example (alice@example.com)", "'runos logout' and 'runos login'", "Nothing was changed"} {
						if !strings.Contains(line, want) {
							t.Errorf("no %q in %q", want, line)
						}
					}
					if utf8.RuneCountInString(line) > 300 || strings.Contains(run.stderr, "[y/N]") {
						t.Errorf("line %q, stderr %q", line, run.stderr)
					}
					// `runos vpn diagnose` calls the trace safe to paste.
					trace, err := os.ReadFile(filepath.Join(os.Getenv("HOME"), ".runos", upTraceFile))
					if err != nil || !strings.Contains(string(trace), "another person approved") {
						t.Errorf("trace %q, error %v, want the refusal", trace, err)
					}
					if strings.Contains(string(trace), "Example") || strings.Contains(string(trace), "@example.com") {
						t.Errorf("the trace names a person: %q", trace)
					}
					if savedRecord(t) != record {
						t.Error("the saved record changed")
					}
					if got := conductor.revokedTokens(); !slices.Equal(got, []string{"rt_new"}) {
						t.Errorf("revoked %v, want the new sign-in alone", got)
					}
				})
			}
		}
	}
}

func TestSignInsThatAskNothing(t *testing.T) {
	login := signInCommands()[0]
	for _, test := range []struct {
		name    string
		prepare func(t *testing.T, conductor *fakeConductor, daemon *fakeDaemon)
	}{
		{name: "the same person", prepare: func(_ *testing.T, c *fakeConductor, _ *fakeDaemon) { c.signInPerson = fakePerson }},
		{name: "a first sign-in", prepare: func(t *testing.T, _ *fakeConductor, _ *fakeDaemon) {
			changeConfig(t, func(cfg map[string]any) { delete(cfg, "roid") })
		}},
		{name: "after runos logout", prepare: func(t *testing.T, _ *fakeConductor, daemon *fakeDaemon) {
			command := &cobra.Command{}
			command.Flags().String("socket", daemon.path, "")
			captureStdout(t, func() {
				if err := runLogout(command, nil); err != nil {
					t.Fatal(err)
				}
			})
		}},
		{name: "another environment", prepare: func(t *testing.T, _ *fakeConductor, _ *fakeDaemon) {
			before := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { serveFakeIdentity(w, r) }))
			t.Cleanup(before.Close)
			storeRoidTestPair(t, before.URL, fakePerson, "rt_before")
			changeConfig(t, func(cfg map[string]any) { cfg["roid"].(map[string]any)["issuer"] = before.URL })
		}},
	} {
		for _, terminal := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, terminal %t", test.name, terminal), func(t *testing.T) {
				conductor, daemon := anotherPersonSetup(t, login)
				// A read of the recorded sign-in must not be what lets the new one in.
				conductor.profile = answerWith(http.StatusOK)
				test.prepare(t, conductor, daemon)
				typeAtTerminal(t, &typed{before: func() { t.Error("the CLI read stdin") }})
				setStdinTerminal(t, terminal)

				run := runSignInCommand(t, login, daemon)

				if run.err != nil {
					t.Fatal(run.err)
				}
				if strings.Contains(run.stderr, "[y/N]") {
					t.Errorf("asked: %q", run.stderr)
				}
			})
		}
	}
}

// The question holds no lock: another command can change the sign-in while it is open, and what
// that command did stays.
func TestASignInThatChangedDuringTheQuestionIsNotOverwritten(t *testing.T) {
	for _, test := range []struct {
		name  string
		other func(t *testing.T, daemon *fakeDaemon)
	}{
		{name: "a logout", other: func(t *testing.T, daemon *fakeDaemon) {
			command := &cobra.Command{}
			command.Flags().String("socket", daemon.path, "")
			if err := runLogout(command, nil); err != nil {
				t.Error(err)
			}
		}},
		{name: "another sign-in", other: func(t *testing.T, _ *fakeDaemon) {
			cfg, err := config.LoadLocal()
			if err != nil {
				t.Error(err)
				return
			}
			if _, err := cfg.UpdateLocal(func(c *config.Config) bool {
				c.ApplyRoidLogin(c.Roid.Issuer, "p_third", c.AccountID, "2026-02-02T00:00:00Z")
				return true
			}); err != nil {
				t.Error(err)
			}
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			command := signInCommands()[0]
			conductor, daemon := anotherPersonSetup(t, command)
			var changed string
			typeAtTerminal(t, &typed{text: "y\n", before: func() {
				test.other(t, daemon)
				changed = savedRecord(t)
			}})

			run := runSignInCommand(t, command, daemon)

			if !errors.Is(run.err, config.ErrSignInChanged) {
				t.Fatalf("error %v, want the changed sign-in", run.err)
			}
			if changed == "" || savedRecord(t) != changed {
				t.Error("the sign-in that waited for its answer changed the record")
			}
			if got := conductor.revokedTokens(); !slices.Contains(got, "rt_new") {
				t.Errorf("revoked %v, want the new sign-in", got)
			}
		})
	}
}
