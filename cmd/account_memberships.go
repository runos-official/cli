package cmd

import (
	"errors"
	"fmt"
	"io"
	"slices"

	"github.com/runos-official/cli/internal/api"
	"github.com/runos-official/cli/internal/auth"
	"github.com/runos-official/cli/internal/config"
)

/*
One person, several accounts.

Conductor authorises a signed-in request by MEMBERSHIP. A person may act on every account they are a
member of. So the CLI asks conductor which accounts those are (GET /user/accounts), and shows them.

The list is advisory here. Conductor still refuses a request to an account the person is not a member
of, so an unreadable list never blocks a sign-in or a switch.
*/

var errNoAPIURL = errors.New("no API URL is configured")

// loadMemberships reads the accounts the login behind token is a member of, and the
// AccountsOmittedTypedCredential-shaped reason when conductor deliberately looked none up for a
// typed credential (contract C-4, ruling R8-5): that is NOT "a member of no account", and every
// caller below treats it as a distinct, named state rather than reading the empty list as such.
func loadMemberships(cfg *config.Config, token string) ([]api.UserAccount, string, error) {
	baseURL := cfg.GetAPIURLQuiet()
	if baseURL == "" {
		return nil, "", errNoAPIURL
	}
	if token == "" {
		return nil, "", auth.ErrNotAuthenticated
	}
	return api.NewClient(baseURL).UserAccounts(token)
}

// signedInMemberships reads the memberships of the active credential, or nil when the CLI is signed
// out or the list could not be read. A legacy API key answers with its own account only; a typed
// credential's list comes back empty with omitted set to api.AccountsOmittedTypedCredential, which
// the caller must show as "not reported", never as "a member of no account".
func signedInMemberships(cfg *config.Config) (accounts []api.UserAccount, omitted string) {
	if !auth.HasCredentials(cfg) {
		return nil, ""
	}
	token, err := auth.ResolveToken(cfg)
	if err != nil {
		return nil, ""
	}
	accounts, omitted, err = loadMemberships(cfg, token)
	if err != nil {
		return nil, ""
	}
	return accounts, omitted
}

func hasMembership(accounts []api.UserAccount, accountID string) bool {
	if accountID == "" {
		return false
	}
	for _, account := range accounts {
		if account.AID == accountID {
			return true
		}
	}
	return false
}

// roidSignInOpens reports whether the active credential is a sign-in whose person is a member of
// accountID. Such a sign-in is not bound to one account, so the switch needs
// no browser (FCR 1462). A credential that is stored for the account wins, as for every sign-in.
func roidSignInOpens(cfg *config.Config, accountID string) bool {
	if cfg.HasStoredCredential(accountID) || auth.Kind(cfg) != auth.CredentialRoid {
		return false
	}
	session, err := auth.RoidSession(cfg)
	if err != nil {
		return false
	}
	identity, err := session.Identity()
	return err == nil && slices.Contains(identity.Accounts, accountID)
}

/*
confirmMembership checks that a stored API key still opens the account it is stored for. Without this
check the switch reported success and the next command was refused.

An unreadable list is NOT a refusal. It is reported on warn and the switch goes ahead, because
conductor still refuses a non-member on every request, and a conductor without the list has nothing
to read.

A typed credential's OMITTED list (contract C-4, ruling R8-5) gets the same treatment, and for the
same reason: conductor deliberately did not look accounts up for this credential type, so an empty
list here is not "this credential is a member of no account" -- it is simply not reported, and must
not be read as a refusal.
*/
func confirmMembership(cfg *config.Config, token, accountID string, warn io.Writer) error {
	memberships, omitted, err := loadMemberships(cfg, token)
	if err != nil {
		fmt.Fprintf(warn, "Could not confirm membership of %s, so switching anyway: %v\n", accountID, err)
		return nil
	}
	if omitted != "" {
		fmt.Fprintf(warn, "The account list is not shown for this credential type, so membership of %s could not be confirmed; switching anyway.\n", accountID)
		return nil
	}
	if hasMembership(memberships, accountID) {
		return nil
	}
	return fmt.Errorf("the saved API key for %s no longer opens that account. Run 'runos account forget %s --yes' to remove it, then 'runos account switch %s' to sign in", accountID, accountID, accountID)
}
