package dynacmd

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/runos-official/cli/internal/manifest"
	"github.com/spf13/cobra"
)

// FCR 3173: a person who revokes a leaked credential can paste the secret
// where the public id goes. The refusal of a run with no terminal lands in
// a CI log, so it must not repeat it.
func TestConfirmDestructive_NeverShowsASecretPastedAsTheID(t *testing.T) {
	for name, secret := range map[string]string{"typed": fakeTypedPAT, "account key": fakeTypedKey, "legacy": fakeLegacyPAT, "roid legacy": fakeRoidRK, "VPN session": fakeVPNSession} {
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

// The same paste reaches two other places: the refusal of an argument that differs from its flag,
// and, with --yes or on a command that asks nothing, the request path.
func TestASecretPastedAsTheIDIsNeverPrintedOrSent(t *testing.T) {
	const id = "0b6f0000-0000-4000-8000-000000000001"
	read := credentialRevoke
	read.Command, read.Method = "account/account-api-keys/show", http.MethodGet
	for name, tc := range map[string]struct {
		def  manifest.Command
		argv []string
	}{
		"the argument differs from the flag": {credentialRevoke, []string{fakeTypedPAT, "--credential", id}},
		"the flag differs from the argument": {credentialRevoke, []string{id, "--credential", fakeTypedPAT, "--yes"}},
		"confirmed with --yes":               {credentialRevoke, []string{fakeLegacyPAT, "--yes"}},
		"a read":                             {read, []string{fakeTypedKey}},
		"a VPN session (FCR 3926)":           {read, []string{fakeVPNSession}},
	} {
		t.Run(name, func(t *testing.T) {
			var sent atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { sent.Add(1) }))
			defer srv.Close()
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			t.Setenv("RUNOS_API_URL", srv.URL)
			t.Setenv("RUNOS_API_KEY", testPAT)
			t.Setenv("RUNOS_ACCOUNT_ID", testAccountID)
			c := NewBuilder(&manifest.Manifest{}, NewExecutor(srv.URL)).buildLeafCommand("x", tc.def)
			c.SetArgs(tc.argv)
			c.SetOut(io.Discard)
			c.SetErr(io.Discard)
			err := c.Execute()
			if err == nil || !strings.Contains(err.Error(), "public id") {
				t.Errorf("err = %v, want one that asks for the public id", err)
			}
			if err != nil && strings.Contains(err.Error(), "runos_") {
				t.Errorf("the refusal repeats the secret: %v", err)
			}
			if n := sent.Load(); n != 0 {
				t.Errorf("%d requests were sent", n)
			}
		})
	}
}
