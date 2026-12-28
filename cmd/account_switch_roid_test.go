package cmd

import (
	"net/http"
	"testing"

	"github.com/runos-official/cli/internal/config"
)

// FCR 1462: a switch ignored the saved sign-in and opened a browser, which waits for ever on a machine
// without one.
func TestAnIdentityServiceSignInSwitchesToAMemberAccountWithoutABrowser(t *testing.T) {
	for _, tc := range []struct {
		name, account string
		switched      bool
	}{
		{"the person is a member", "bbbbb", true},
		{"the person is not a member", "zzzzz", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := signedInRoid(t, []string{"aaaaa", "bbbbb"}, http.NotFoundHandler())
			cfg.DefaultClusterID = "c1"
			command, daemon := switchTestCommandWithDaemon(t)

			switched, err := switchWithStoredCredential(command, cfg, tc.account, "aaaaa")

			if switched != tc.switched || err != nil {
				t.Fatalf("switched = %v, err = %v, want %v", switched, err, tc.switched)
			}
			if !tc.switched {
				if cfg.AccountID != "aaaaa" || cfg.DefaultClusterID != "c1" {
					t.Errorf("the config changed: account %q, cluster %q", cfg.AccountID, cfg.DefaultClusterID)
				}
				return
			}
			assertHasCall(t, daemon.recorded(), "down")
			saved, err := config.Load()
			if err != nil {
				t.Fatal(err)
			}
			if saved.AccountID != tc.account || saved.DefaultClusterID != "" || !saved.HasRoidSignIn() {
				t.Errorf("saved account %q, cluster %q, signed in %v", saved.AccountID, saved.DefaultClusterID, saved.HasRoidSignIn())
			}
		})
	}
}
