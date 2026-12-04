package dynacmd

import (
	"slices"
	"testing"

	"github.com/runos-official/cli/internal/backupfixture"
	"github.com/runos-official/cli/internal/config"
)

// The check of the confirmation runs before the token is resolved, because to resolve it can
// refresh a sign-in and write the config over the change of the other shell. A saved sign-in
// with no credential shows the order: the move is reported, not the missing credential.
func TestMovedSignInIsRefusedBeforeTheToken(t *testing.T) {
	c := newBackupFixture(t)
	t.Setenv("RUNOS_API_KEY", "")
	t.Setenv("RUNOS_ACCOUNT_ID", "")
	if err := (&config.Config{AccountID: backupfixture.OtherAccountID, ConductorURL: c.URL}).Save(); err != nil {
		t.Fatal(err)
	}
	confirmed := Destination{accountID: backupfixture.AccountID, apiURL: c.URL}
	cmdDef, ok := BackupReporter{Manifest: backupfixture.Manifest()}.deleteCommand()
	if !ok {
		t.Fatal("the fixture manifest has no backup delete command")
	}

	_, err := NewExecutor(c.URL).executeWithInput(cmdDef, nil, map[string]any{"integrationId": "intg1"}, "",
		requestOptions{confirmed: confirmed})

	if movedSignIn(err) == nil {
		t.Errorf("error = %v, want the moved sign-in", err)
	}
	if got := c.Lines(); len(got) != 0 {
		t.Errorf("requests = %v", got)
	}
}

// Every request that one confirmation covers, on both surfaces, with the scenarios of the
// shared table that change the saved sign-in before it, or the reason why none does.
func TestEveryRequestOfAConfirmationIsCovered(t *testing.T) {
	requests := []struct {
		request   string
		scenarios []string
		reason    string
	}{
		{request: "owner delete, command line", reason: "the first request of the confirmation; an answered question that moved is refused by TestConfirmedDestinationCannotMove"},
		{request: "owner delete, MCP", reason: "the first request of the confirmation; one config read gives path and credential (TestMCPRequestPathAndCredentialComeFromOneConfig)"},
		{request: "follow of the owner delete job", scenarios: []string{
			"account: during the service delete, before the first poll", "account: during the follow of the service delete",
			"account: during a follow that then fails", "API address: during the service delete, before the first poll"}},
		{request: "delete by owner", scenarios: []string{
			"account: during the cluster delete", "account: between two deletes by owner",
			"account: during the follow of the service delete", "API address: between two deletes by owner"}},
		{request: "follow of a backup delete job", scenarios: []string{
			"account: during the first delete by owner", "account: during a backup delete, before the first poll"}},
		{request: "read of a deletion, every page", scenarios: []string{
			"account: during the follow of the first delete by owner", "account: between two pages of a deletion",
			"account: during the follow of a backup delete", "account: between two pages of a backup delete"}},
		{request: "runos follow, runos jobs follow, jobs_follow", reason: "they send no delete and answer no confirmation, so they bind nothing"},
	}
	var known []string
	for _, s := range backupfixture.SignInScenarios() {
		known = append(known, s.Name)
	}
	for _, r := range requests {
		if len(r.scenarios) == 0 && r.reason == "" {
			t.Errorf("%s has no scenario and no reason", r.request)
		}
		for _, name := range r.scenarios {
			if !slices.Contains(known, name) {
				t.Errorf("%s names a scenario that does not exist: %s", r.request, name)
			}
		}
	}
}
