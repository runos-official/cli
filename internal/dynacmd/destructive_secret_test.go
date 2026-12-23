package dynacmd

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// FCR 3173: a person who revokes a leaked credential can paste the secret
// where the public id goes. The refusal of a run with no terminal lands in
// a CI log, so it must not repeat it.
func TestConfirmDestructive_NeverShowsASecretPastedAsTheID(t *testing.T) {
	for name, secret := range map[string]string{"typed": fakeTypedPAT, "account key": fakeTypedKey, "legacy": fakeLegacyPAT, "roid legacy": fakeRoidRK} {
		t.Run(name, func(t *testing.T) {
			c := &cobra.Command{Use: "revoke"}
			c.Flags().Bool("yes", false, "")
			err := confirmDestructive(c, credentialRevoke, []string{secret})
			if err == nil {
				t.Fatal("the call was not refused")
			}
			if strings.Contains(err.Error(), secret) {
				t.Errorf("the refusal repeats the secret: %v", err)
			}
			if !strings.Contains(err.Error(), "public id") {
				t.Errorf("the refusal does not ask for the public id: %v", err)
			}
		})
	}
}
