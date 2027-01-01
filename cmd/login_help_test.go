package cmd

import (
	"strings"
	"testing"
)

func TestLoginHelpNamesTheChange(t *testing.T) {
	if !strings.Contains(loginCmd.Long, "type c and press Enter") {
		t.Error("login help must name the key to switch to a code")
	}
}

// FCR 2536: --account-id is a flag of login only, and an account switch
// with no saved credential for the target starts a browser sign-in. The
// help must name the setting that works with a machine key.
func TestLoginHelpNamesAWorkingAccountOverride(t *testing.T) {
	if strings.Contains(loginCmd.Long, "--account-id on individual commands") {
		t.Error("the help names a flag that the other commands do not have")
	}
	if !strings.Contains(loginCmd.Long, "RUNOS_ACCOUNT_ID") {
		t.Error("the help does not name RUNOS_ACCOUNT_ID")
	}
}
