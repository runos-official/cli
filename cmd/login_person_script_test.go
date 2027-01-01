//go:build !windows

package cmd

import (
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/runos-official/cli/internal/filelock"
	"github.com/runos-official/cli/internal/signinfixture"
)

// stopBound is how long a stopped sign-in has to end its credential. A request that the program
// waits for instead ends only at the 10 seconds of the HTTP client.
const stopBound = 8 * time.Second

// scriptProgram is the built CLI as a script runs it.
type scriptProgram struct {
	command        *exec.Cmd
	stdout, stderr strings.Builder
	ended          chan struct{}
}

func startScript(t *testing.T, binary string, args ...string) *scriptProgram {
	t.Helper()
	p := &scriptProgram{command: exec.Command(binary, args...), ended: make(chan struct{})}
	p.command.Stdin = strings.NewReader("y\n")
	// writeConfig leaves an empty RUNOS_API_KEY, which the program refuses.
	p.command.Env = slices.DeleteFunc(os.Environ(), func(v string) bool { return strings.HasPrefix(v, "RUNOS_API_KEY=") })
	p.command.Stdout, p.command.Stderr = &p.stdout, &p.stderr
	if err := p.command.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = p.command.Process.Kill()
		<-p.ended
	})
	go func() { _ = p.command.Wait(); close(p.ended) }()
	return p
}

// end waits for the program and returns its exit code.
func (p *scriptProgram) end(t *testing.T, within time.Duration) int {
	t.Helper()
	select {
	case <-p.ended:
	case <-time.After(within):
		t.Fatalf("the program did not end within %s", within)
	}
	return p.command.ProcessState.ExitCode()
}

// anotherPersonAtAScript is a recorded sign-in of fakePerson and an approval by another person.
func anotherPersonAtAScript(t *testing.T) *fakeConductor {
	t.Helper()
	conductor := newFakeConductor(t)
	conductor.tokenAnswer, conductor.signInPerson = namedTokens, "p_other"
	writeConfig(t, conductor.server.URL, "aaaaa", true)
	return conductor
}

// A stop while the CLI asks whether the recorded sign-in is over reports a stop and ends the new
// sign-in at once, whatever that check waits for. RunOS Desktop runs this command and stops it so.
func TestAStopDuringTheCheckOfTheRecordedSignInEndsTheNewOne(t *testing.T) {
	binary := cursorGuardBinary(t)
	for _, test := range []struct {
		name string
		// block makes the check wait, and closes reached when the program has got there. release
		// ends the wait.
		block func(t *testing.T, c *fakeConductor, reached func(), release <-chan struct{})
		// refresh is the refresh token that the recorded sign-in must hold afterwards.
		refresh string
		// answersAfter says that the request must end after the revocation, not before.
		answersAfter bool
	}{
		{name: "a session lock that another process holds", refresh: "rt_fixture",
			block: func(t *testing.T, c *fakeConductor, reached func(), release <-chan struct{}) {
				path := filepath.Join(os.Getenv("HOME"), ".runos", "roid.lock")
				// The accounts are the last read before the check.
				c.onAccounts = func() {
					unlock, err := filelock.Lock(path)
					if err != nil {
						t.Error(err)
						return
					}
					go func() { <-release; unlock() }()
					reached()
				}
			}},
		{name: "a profile read that does not answer", refresh: "rt_fixture",
			block: func(_ *testing.T, c *fakeConductor, reached func(), release <-chan struct{}) {
				c.profile = func(_ http.ResponseWriter, r *http.Request) {
					reached()
					select {
					case <-release:
					case <-r.Context().Done():
					}
				}
			}},
		// The answer holds the only copy of the next refresh token, so the program still takes it.
		{name: "a renewal that is on its way", refresh: "rt_rotated", answersAfter: true,
			block: func(_ *testing.T, c *fakeConductor, reached func(), release <-chan struct{}) {
				c.renewal = func(w http.ResponseWriter, _ *http.Request) {
					reached()
					<-release
					respondJSON(w, http.StatusOK, `{"access_token":"at_renewed","refresh_token":"rt_rotated","expires_in":600}`)
				}
			}},
	} {
		t.Run(test.name, func(t *testing.T) {
			conductor := anotherPersonAtAScript(t)
			reached, release := make(chan struct{}), make(chan struct{})
			var once, freed sync.Once
			free := func() { freed.Do(func() { close(release) }) }
			t.Cleanup(free)
			test.block(t, conductor, func() { once.Do(func() { close(reached) }) }, release)
			before := savedRecord(t)
			program := startScript(t, binary, "login", "--no-browser", "--json")

			select {
			case <-reached:
			case <-program.ended:
				t.Fatalf("the program ended before the check: %s", program.stdout.String())
			case <-time.After(60 * time.Second):
				t.Fatal("the program did not reach the check")
			}
			// The lock is taken before the program asks for it, so give it time to get there.
			time.Sleep(time.Second)
			if err := program.command.Process.Signal(syscall.SIGTERM); err != nil {
				t.Fatal(err)
			}
			for deadline := time.Now().Add(stopBound); len(conductor.revokedTokens()) == 0; time.Sleep(10 * time.Millisecond) {
				if time.Now().After(deadline) {
					t.Fatalf("the new sign-in was not ended within %s of the stop", stopBound)
				}
			}
			if test.answersAfter {
				free()
			}
			code := program.end(t, stopBound)

			if code != 1 || !strings.Contains(program.stdout.String(), `"event":"error","reason":"cancelled"`) {
				t.Errorf("exit code %d, events %q, want 1 and the reason cancelled", code, program.stdout.String())
			}
			if got := conductor.revokedTokens(); !slices.Equal(got, []string{"rt_new"}) {
				t.Errorf("revoked %v, want the new sign-in alone", got)
			}
			if savedRecord(t) != before {
				t.Error("a stopped sign-in changed the saved record")
			}
			if got := signinfixture.RefreshToken(t, conductor.server.URL, fakePerson); got != test.refresh {
				t.Errorf("the recorded sign-in holds %q, want %q", got, test.refresh)
			}
		})
	}
}

// With a pipe on stdin, or with --json, the built program is a script: it asks nothing, reads no
// answer and leaves one line on stderr.
func TestTheBuiltProgramRefusesAScriptWithOneLine(t *testing.T) {
	binary := cursorGuardBinary(t)
	for _, test := range []struct {
		name  string
		flags []string
	}{{name: "a pipe"}, {name: "json", flags: []string{"--json"}}} {
		t.Run(test.name, func(t *testing.T) {
			conductor := newFakeConductor(t)
			conductor.tokenAnswer, conductor.signInPerson = namedTokens, "p_other"
			writeConfig(t, conductor.server.URL, "aaaaa", true)
			before := savedRecord(t)
			program := exec.Command(binary, append([]string{"login", "--no-browser"}, test.flags...)...)
			program.Stdin = strings.NewReader("y\n")
			program.Env = slices.DeleteFunc(os.Environ(), func(v string) bool { return strings.HasPrefix(v, "RUNOS_API_KEY=") })
			var stdout, stderr strings.Builder
			program.Stdout, program.Stderr = &stdout, &stderr

			err := program.Run()

			if code := program.ProcessState.ExitCode(); code != 1 {
				t.Fatalf("exit code %d (%v), want 1: %s", code, err, stderr.String())
			}
			// A machine with no credential store of its own says so before anything else.
			lines := slices.DeleteFunc(strings.Split(strings.TrimSpace(stderr.String()), "\n"), func(line string) bool {
				return strings.HasPrefix(line, "WARNING: no OS credential store")
			})
			const want = "Error: Bob Example (bob@example.com) approved, but p_fixture is signed in here. Nothing was changed. Run 'runos logout' first"
			if !slices.Equal(lines, []string{want}) {
				t.Errorf("stderr %q, want one line %q", lines, want)
			}
			if strings.Contains(stdout.String(), "[y/N]") {
				t.Errorf("asked: %q", stdout.String())
			}
			if savedRecord(t) != before {
				t.Error("the saved record changed")
			}
			if got := conductor.revokedTokens(); !slices.Equal(got, []string{"rt_new"}) {
				t.Errorf("revoked %v, want the new sign-in alone", got)
			}
		})
	}
}
