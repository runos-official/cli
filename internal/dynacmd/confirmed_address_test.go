package dynacmd

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/backupfixture"
	"github.com/runos-official/cli/internal/config"
)

// A follow that breaks on the network after a move answers with a request error, which names
// the address. Its user name must not reach the report of the move: as the only credential of
// an address it can be a token.
func TestBrokenFollowAfterAMoveNamesNoCredential(t *testing.T) {
	home := backupfixture.New(t).SetupSwitchableHome(t)
	var address string
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		backupfixture.SaveSignIn(t, home, backupfixture.OtherAccountID, address)
		panic(http.ErrAbortHandler)
	}))
	t.Cleanup(server.Close)
	for _, user := range []string{"zz-token@", "zz-user:zz-secret@"} {
		address = strings.Replace(server.URL, "://", "://"+user, 1)
		backupfixture.SaveSignIn(t, home, backupfixture.AccountID, address)
		var report bytes.Buffer
		reporter := BackupReporter{Out: &report, Confirmed: Destination{accountID: backupfixture.AccountID, apiURL: address}}

		_, err := reporter.follow(context.Background(), backupfixture.DeleteJobID)

		if movedSignIn(err) == nil || !strings.Contains(err.Error(), "request failed") {
			t.Fatalf("error = %v, want the broken request and the move", err)
		}
		if text := err.Error() + report.String(); strings.Contains(text, "zz-") {
			t.Errorf("the text holds a part of the credential: %s", text)
		}
	}
}

// The user name and password of an address are never sent (FCR 3288), so a change of them alone is
// no move. Every other part of the address still counts.
func TestOnlyTheUserInfoOfAnAddressIsNoMove(t *testing.T) {
	const confirmed = "https://zz-user:zz-secret@api.example.test"
	d := Destination{accountID: "acct1", apiURL: confirmed}
	for saved, moved := range map[string]bool{
		confirmed:                              false,
		"https://other@api.example.test":       false,
		"https://api.example.test":             false,
		"https://other.example.test":           true,
		"https://api.example.test?token=other": true,
		"https://zz-user@api.example.test/v2":  true,
	} {
		t.Setenv("RUNOS_API_URL", "")
		t.Setenv("RUNOS_ACCOUNT_ID", "")
		err := d.StillSaved(&config.Config{AccountID: "acct1", ConductorURL: saved})
		if (movedSignIn(err) != nil) != moved {
			t.Errorf("%s: err = %v, want moved %v", saved, err, moved)
		}
	}
}
