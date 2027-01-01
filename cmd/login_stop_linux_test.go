package cmd

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/runos-official/cli/internal/testterminal"
)

// A stop of the built program after the sign-in service issued its credential, on a real terminal.
// The CLI exits 1, ends the new sign-in and leaves the recorded one as it was.
func TestStoppingLoginAfterTheTokenAnswerEndsTheNewSignIn(t *testing.T) {
	binary := cursorGuardBinary(t)
	for _, test := range []struct {
		name  string
		flags []string
		stop  func(t *testing.T, program *exec.Cmd, keyboard *os.File)
		// shown is what the person still reads. A closed terminal shows nothing.
		shown string
	}{
		{name: "Ctrl-C", shown: "Error: the sign-in was stopped before it was saved. Nothing was changed",
			stop: func(t *testing.T, _ *exec.Cmd, keyboard *os.File) {
				if _, err := keyboard.Write([]byte{3}); err != nil {
					t.Fatal(err)
				}
			}},
		{name: "SIGTERM with events", flags: []string{"--json"}, shown: `"event":"error","reason":"cancelled"`,
			stop: func(t *testing.T, program *exec.Cmd, _ *os.File) {
				if err := program.Process.Signal(syscall.SIGTERM); err != nil {
					t.Fatal(err)
				}
			}},
		{name: "a closed terminal", stop: func(t *testing.T, _ *exec.Cmd, keyboard *os.File) {
			if err := keyboard.Close(); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			conductor := newFakeConductor(t)
			conductor.tokenAnswer, conductor.identityAsked = newTokens, make(chan struct{}, 1)
			writeConfig(t, conductor.server.URL, "aaaaa", true)
			before := savedRecord(t)
			keyboard, terminal := testterminal.Open(t)
			program := exec.Command(binary, append([]string{"login", "--no-browser"}, test.flags...)...)
			program.Stdin, program.Stdout, program.Stderr = terminal, terminal, terminal
			// writeConfig leaves an empty RUNOS_API_KEY, which the program refuses.
			program.Env = slices.DeleteFunc(os.Environ(), func(v string) bool { return strings.HasPrefix(v, "RUNOS_API_KEY=") })
			// The terminal is the one that sends the program its signals.
			program.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
			if err := program.Start(); err != nil {
				t.Fatal(err)
			}
			ended := make(chan struct{})
			t.Cleanup(func() {
				_ = program.Process.Kill()
				<-ended
			})
			go func() { _ = program.Wait(); close(ended) }()
			// A read of the terminal that waits would hold it open, so nothing reads the case that
			// closes it. The few lines of the program fit in its buffer.
			var screen bytes.Buffer
			read := make(chan struct{})
			if test.shown == "" {
				close(read)
			} else {
				go func() { _, _ = io.Copy(&screen, keyboard); close(read) }()
			}

			select {
			case <-conductor.identityAsked:
			case <-ended:
				terminal.Close()
				<-read
				t.Fatalf("the program ended before it read who signed in (%s): %q", program.ProcessState, screen.String())
			case <-time.After(60 * time.Second):
				t.Fatal("the program did not read who signed in")
			}
			test.stop(t, program, keyboard)
			select {
			case <-ended:
			case <-time.After(60 * time.Second):
				t.Fatal("the program did not end")
			}
			terminal.Close()
			<-read

			if code := program.ProcessState.ExitCode(); code != 1 {
				t.Errorf("exit code %d (%s), want 1", code, program.ProcessState)
			}
			if got := conductor.revokedTokens(); !slices.Equal(got, []string{"rt_new"}) {
				t.Errorf("revoked %v, want the new sign-in alone", got)
			}
			if savedRecord(t) != before {
				t.Error("a stopped sign-in changed the saved record")
			}
			if !strings.Contains(screen.String(), test.shown) {
				t.Errorf("no %q in %q", test.shown, screen.String())
			}
		})
	}
}
