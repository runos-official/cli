package cmd

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/runos-official/cli/internal/config"
	"github.com/spf13/cobra"
)

func switchTestCommand() *cobra.Command {
	command := &cobra.Command{}
	command.Flags().BoolP("json", "j", false, "")
	registerSocketFlag(command)
	command.SetOut(&bytes.Buffer{})
	command.SetErr(&bytes.Buffer{})
	return command
}

// switchTestCommandWithDaemon is switchTestCommand pointed at a fake daemon. A switch that changes
// account sends the daemon `down`, so a test of one must never leave --socket at the default.
func switchTestCommandWithDaemon(t *testing.T) (*cobra.Command, *fakeDaemon) {
	t.Helper()
	daemon := newFakeDaemon(t)
	command := switchTestCommand()
	_ = command.Flags().Set("socket", daemon.path)
	return command, daemon
}

// Nothing stored means the browser, exactly as before. This is every switch on
// the first run after an upgrade, so it must not become an error.
func TestStoredSwitchDefersToTheBrowserWhenItHasNothing(t *testing.T) {
	cfg := &config.Config{}
	cfg.RememberAccount("bbbbb", "2026-01-01T00:00:00Z")
	switched, err := switchWithStoredCredential(switchTestCommand(), cfg, "bbbbb", "aaaaa")
	if switched || err != nil {
		t.Fatalf("expected a deferral, got switched=%v err=%v", switched, err)
	}
}

/*
Switching to the account you are already on must NOT open a browser.

Reported by an operator the first time they hit it: it reads as the CLI having
lost the session it had just used. Refreshing a sign-in is what `runos login`
is for.
*/
func TestSwitchingToTheCurrentAccountDoesNotSignInAgain(t *testing.T) {
	cfg := &config.Config{}
	// A resolvable credential: a stored PAT needs no network to resolve.
	cfg.ApplyAPIKeyLogin("aaaaa", "pat-a", "2026-01-01T00:00:00Z")

	switched, err := switchWithStoredCredential(switchTestCommand(), cfg, "aaaaa", "aaaaa")
	if !switched || err != nil {
		t.Fatalf("expected a no-op switch, got switched=%v err=%v", switched, err)
	}
}

/*
Unless the credential it is already using is dead.

"Already on it" is unhelpful when the token behind it no longer works: the next
command would be the one to find out.
*/
func TestSwitchingToTheCurrentAccountSignsInWhenItsCredentialIsDead(t *testing.T) {
	cfg := &config.Config{AccountID: "aaaaa"}
	switched, err := switchWithStoredCredential(switchTestCommand(), cfg, "aaaaa", "aaaaa")
	if switched || err != nil {
		t.Fatalf("expected a deferral to the browser, got switched=%v err=%v", switched, err)
	}
}

/*
A dead sign-in must leave the account UNCHANGED before falling back.

Activating and then failing would mean the switch both failed and changed the account, so the next
command would talk to the wrong one. The identity service refuses every refresh here.
*/
func TestADeadSignInDoesNotLeaveTheAccountChanged(t *testing.T) {
	refusing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		respondJSON(w, http.StatusBadRequest, `{"error":"invalid_grant"}`)
	}))
	t.Cleanup(refusing.Close)
	writeConfig(t, newFakeConductor(t).server.URL, "bbbbb", true)
	moveSignInTo(t, refusing.URL)
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}

	switched, err := switchWithStoredCredential(switchTestCommand(), cfg, "aaaaa", "bbbbb")

	if switched || err != nil {
		t.Fatalf("expected a deferral to the browser, got switched=%v err=%v", switched, err)
	}
	if saved := readConfig(t)["account_id"]; cfg.AccountID != "bbbbb" || saved != "bbbbb" {
		t.Fatalf("the failed switch changed the active account to %q (saved %v)", cfg.AccountID, saved)
	}
}
