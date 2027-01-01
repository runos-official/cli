//go:build unix

package roidauth

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"testing"
	"time"
)

const signalVariable = "RUNOS_TEST_FINISH_SIGNAL"

// runSignalled runs one case of TestSignalledProcess in a process of its own, which the signals can
// end without ending the tests.
func runSignalled(t *testing.T, name string) (*os.ProcessState, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestSignalledProcess$")
	child.Env = append(os.Environ(), signalVariable+"="+name)
	out, _ := child.CombinedOutput()
	return child.ProcessState, string(out)
}

// Between the token answer and the saved record, a stop of the command ends the new sign-in.
func TestASignalDuringFinishLoginRevokesTheNewCredential(t *testing.T) {
	for _, name := range []string{"interrupt", "terminate", "hangup", "a second hangup during the revocation", "an ignored hangup"} {
		t.Run(name, func(t *testing.T) {
			if state, out := runSignalled(t, name); !state.Success() || !strings.Contains(out, "signalled case done") {
				t.Fatalf("the process ended with %s:\n%s", state, out)
			}
		})
	}
}

// A person can leave a wait that does not end: the second Ctrl-C or SIGTERM ends the process.
func TestASecondSignalEndsTheProcess(t *testing.T) {
	state, out := runSignalled(t, "a second signal")
	status, ok := state.Sys().(syscall.WaitStatus)
	if !ok || !status.Signaled() || status.Signal() != syscall.SIGTERM {
		t.Fatalf("the process ended with %s, want SIGTERM:\n%s", state, out)
	}
}

// heed takes away an ignore that the process inherited, so that a case does not depend on how the
// tests were started.
func heed(s os.Signal) {
	got := make(chan os.Signal, 1)
	signal.Notify(got, s)
	signal.Stop(got)
}

func send(t *testing.T, s syscall.Signal) {
	if err := syscall.Kill(os.Getpid(), s); err != nil {
		t.Error(err)
	}
}

// waitForStop reports whether ctx ended in time.
func waitForStop(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(10 * time.Second):
		return errors.New("the signal did not stop the sign-in")
	}
}

// TestSignalledProcess is the process of the signal tests.
func TestSignalledProcess(t *testing.T) {
	name := os.Getenv(signalVariable)
	if name == "" {
		return
	}
	f := newFakeRoid(t)
	store := newMemStore()
	s := newTestSession(t, f, store)
	f.approve()
	first := map[string]syscall.Signal{
		"interrupt": syscall.SIGINT, "terminate": syscall.SIGTERM, "hangup": syscall.SIGHUP,
		"a second hangup during the revocation": syscall.SIGHUP, "an ignored hangup": syscall.SIGHUP,
		"a second signal": syscall.SIGINT,
	}[name]
	heed(first)
	if name == "an ignored hangup" {
		signal.Ignore(syscall.SIGHUP)
	}
	if name == "a second hangup during the revocation" {
		f.intercept = func(_ http.ResponseWriter, r *http.Request) bool {
			if r.URL.Path == "/cli/logout" {
				send(t, syscall.SIGHUP)
				time.Sleep(200 * time.Millisecond)
			}
			return false
		}
	}

	_, err := s.LoginAndPublish(context.Background(), nil, func(ctx context.Context, _ Identity) error {
		send(t, first)
		if name == "an ignored hangup" {
			time.Sleep(200 * time.Millisecond)
			return ctx.Err()
		}
		err := waitForStop(ctx)
		if name == "a second signal" {
			send(t, syscall.SIGTERM)
			time.Sleep(10 * time.Second)
		}
		return err
	}, nil)

	if name == "an ignored hangup" {
		if err != nil || revocations(f) != 0 {
			t.Fatalf("an ignored signal stopped the sign-in: %v", err)
		}
	} else if !errors.Is(err, ErrSignInInterrupted) || revocations(f) != 1 || len(store.items) != 0 {
		t.Fatalf("LoginAndPublish returned %v after %d logout calls and %d store items", err, revocations(f), len(store.items))
	}
	os.Stdout.WriteString("signalled case done\n")
}
