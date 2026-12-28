package cmd

import (
	"io"
	"testing"

	"github.com/spf13/cobra"

	"github.com/runos-official/cli/internal/config"
)

func forgetAccount(t *testing.T, socketPath, accountID string) error {
	t.Helper()
	cmd := &cobra.Command{Use: "forget", Args: cobra.ExactArgs(1), RunE: runAccountForget, SilenceUsage: true, SilenceErrors: true}
	cmd.Flags().String("socket", "", "")
	cmd.Flags().Bool("json", false, "")
	cmd.Flags().Bool("yes", false, "")
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	cmd.SetArgs([]string{accountID, "--yes", "--socket", socketPath})
	return cmd.Execute()
}

// Forgetting the active account is a sign-out. It must end the sign-in and not only its record: a later
// `runos logout` finds no record and can not end it any more.
func TestForgettingTheActiveAccountEndsTheSignIn(t *testing.T) {
	conductor := newFakeConductor(t)
	daemon := newFakeDaemon(t)
	writeConfig(t, conductor.server.URL, "aaaaa", false)
	issuer := newLeftoverIssuer(t)
	store := seedLeftoverSignIn(t, issuer.server.URL).(leftoverStore)

	if err := forgetAccount(t, daemon.path, "aaaaa"); err != nil {
		t.Fatalf("forget: %v", err)
	}

	if issuer.revokes() != 1 || store.refreshStillThere() {
		t.Errorf("%d ends of the sign-in at the service, secret still stored: %v", issuer.revokes(), store.refreshStillThere())
	}
	if cfg := readConfig(t); cfg["roid"] != nil || (cfg["account_id"] != nil && cfg["account_id"] != "") {
		t.Errorf("sign-in %v and account %v stay in the config", cfg["roid"], cfg["account_id"])
	}
}

func TestForgettingTheActiveAccountChangesNothingWhenTheSignInCanNotEnd(t *testing.T) {
	conductor := newFakeConductor(t)
	daemon := newFakeDaemon(t)
	writeConfig(t, conductor.server.URL, "aaaaa", false)
	issuer := newLeftoverIssuer(t)
	store := seedLeftoverSignIn(t, issuer.server.URL).(leftoverStore)
	t.Setenv("RUNOS_CREDENTIAL_PASSPHRASE", "mistyped passphrase")

	if err := forgetAccount(t, daemon.path, "aaaaa"); err == nil {
		t.Fatal("forget reported success and left the sign-in behind")
	}

	cfg, err := config.Load()
	if err != nil || cfg.Roid == nil || cfg.AccountID != "aaaaa" {
		t.Fatalf("the record of the sign-in is gone: %+v, %v", cfg, err)
	}
	if issuer.revokes() != 0 || !store.refreshStillThere() {
		t.Error("the sign-in changed after the store could not open")
	}
}

func TestForgettingAnotherAccountKeepsTheSignIn(t *testing.T) {
	conductor := newFakeConductor(t)
	daemon := newFakeDaemon(t)
	writeConfig(t, conductor.server.URL, "aaaaa", false)
	issuer := newLeftoverIssuer(t)
	store := seedLeftoverSignIn(t, issuer.server.URL).(leftoverStore)

	if err := forgetAccount(t, daemon.path, "bbbbb"); err != nil {
		t.Fatalf("forget: %v", err)
	}

	if issuer.revokes() != 0 || !store.refreshStillThere() || readConfig(t)["roid"] == nil {
		t.Error("forgetting another account ended the sign-in")
	}
}
