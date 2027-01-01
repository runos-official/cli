package cmd

import (
	"os"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/runos-official/cli/internal/testterminal"
)

// terminalProgram is the built CLI on a real terminal, with what it shows.
type terminalProgram struct {
	keyboard *os.File
	screen   strings.Builder
	shown    chan string
	ended    chan struct{}
	command  *exec.Cmd
}

func startAtTerminal(t *testing.T, binary string, typedBefore string, args ...string) *terminalProgram {
	t.Helper()
	keyboard, terminal := testterminal.Open(t)
	p := &terminalProgram{keyboard: keyboard, shown: make(chan string, 64), ended: make(chan struct{}), command: exec.Command(binary, args...)}
	// What is typed now waits in the terminal until a program reads it.
	if _, err := keyboard.WriteString(typedBefore); err != nil {
		t.Fatal(err)
	}
	p.command.Stdin, p.command.Stdout, p.command.Stderr = terminal, terminal, terminal
	// writeConfig leaves an empty RUNOS_API_KEY, which the program refuses.
	p.command.Env = slices.DeleteFunc(os.Environ(), func(v string) bool { return strings.HasPrefix(v, "RUNOS_API_KEY=") })
	p.command.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	if err := p.command.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = p.command.Process.Kill()
		<-p.ended
	})
	go func() {
		_ = p.command.Wait()
		terminal.Close()
		close(p.ended)
	}()
	go func() {
		defer close(p.shown)
		buffer := make([]byte, 4096)
		for {
			n, err := keyboard.Read(buffer)
			if n > 0 {
				p.shown <- string(buffer[:n])
			}
			if err != nil {
				return
			}
		}
	}()
	return p
}

// await reads the screen until it shows want. An empty want reads until the program closed the
// terminal.
func (p *terminalProgram) await(t *testing.T, want string) {
	t.Helper()
	deadline := time.After(60 * time.Second)
	for want == "" || !strings.Contains(p.screen.String(), want) {
		select {
		case text, open := <-p.shown:
			if !open {
				if want != "" {
					t.Fatalf("the program did not show %q: %q", want, p.screen.String())
				}
				return
			}
			p.screen.WriteString(text)
		case <-deadline:
			t.Fatalf("no %q on the screen: %q", want, p.screen.String())
		}
	}
}

// end waits for the program and returns its exit code.
func (p *terminalProgram) end(t *testing.T) int {
	t.Helper()
	p.await(t, "")
	select {
	case <-p.ended:
	case <-time.After(60 * time.Second):
		t.Fatal("the program did not end")
	}
	return p.command.ProcessState.ExitCode()
}

// The built program asks at a real terminal. A line that was typed before the question does not
// answer it.
func TestTheQuestionAtARealTerminal(t *testing.T) {
	binary := cursorGuardBinary(t)
	for _, test := range []struct {
		name, typedBefore, answer string
		code                      int
		// revoked is the one token that the program ends.
		revoked, shown string
	}{
		{name: "yes", answer: "y\n", revoked: "rt_fixture", shown: "Signed in as Bob Example (bob@example.com)."},
		{name: "no after an earlier yes", typedBefore: "y\n", answer: "n\n", code: 1, revoked: "rt_new", shown: "Error: Sign-in cancelled. Nothing was changed"},
		{name: "the end of input", answer: "\x04", code: 1, revoked: "rt_new", shown: "Error: Sign-in cancelled. Nothing was changed"},
		{name: "Ctrl-C", answer: "\x03", code: 1, revoked: "rt_new", shown: "Error: the sign-in was stopped before it was saved. Nothing was changed"},
	} {
		t.Run(test.name, func(t *testing.T) {
			conductor := newFakeConductor(t)
			conductor.tokenAnswer, conductor.signInPerson = namedTokens, "p_other"
			writeConfig(t, conductor.server.URL, "aaaaa", true)
			before := savedRecord(t)

			program := startAtTerminal(t, binary, test.typedBefore, "login", "--no-browser")
			program.await(t, "[y/N] ")
			if _, err := program.keyboard.WriteString(test.answer); err != nil {
				t.Fatal(err)
			}
			code := program.end(t)

			if code != test.code {
				t.Errorf("exit code %d, want %d: %q", code, test.code, program.screen.String())
			}
			if got := conductor.revokedTokens(); !slices.Equal(got, []string{test.revoked}) {
				t.Errorf("revoked %v, want %s alone", got, test.revoked)
			}
			if test.code != 0 && savedRecord(t) != before {
				t.Error("the saved record changed")
			}
			if !strings.Contains(program.screen.String(), test.shown) {
				t.Errorf("no %q in %q", test.shown, program.screen.String())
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
