package cmd

import (
	"bytes"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/config"
)

/*
One person, several accounts, against the fake conductor and the fake identity service.

Conductor authorises a signed-in request by membership, so one sign-in opens every account its person
is a member of. These tests hold the CLI to three things: a switch to a member account needs no
browser, a browser sign-in opens the account that was asked for or changes nothing, and a stored API
key that lost its account does not switch.
*/

// membershipTestConfig is an in-memory config pointed at the fake conductor, under a temp HOME so a
// Save lands nowhere real.
func membershipTestConfig(t *testing.T, apiURL string) *config.Config {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("RUNOS_API_KEY", "")
	t.Setenv("RUNOS_API_URL", "")
	t.Setenv("RUNOS_ACCOUNT_ID", "")
	return &config.Config{ConductorURL: apiURL}
}

// signInWithTheBrowserAtOnce lets a command that opens a browser run without one, and without the
// pause before it.
func signInWithTheBrowserAtOnce(t *testing.T) {
	t.Helper()
	previousDelay, previousOpen := browserOpenDelay, launchBrowser
	browserOpenDelay = 0
	launchBrowser = func(string) (<-chan error, error) { return nil, errors.New("no browser in a test") }
	t.Cleanup(func() { browserOpenDelay, launchBrowser = previousDelay, previousOpen })
}

func TestAStoredAPIKeyOfAMemberAccountSwitchesWithoutABrowser(t *testing.T) {
	conductor := newFakeConductor(t)
	conductor.memberships = []string{"bbbbb"}
	cfg := membershipTestConfig(t, conductor.server.URL)
	cfg.ApplyAPIKeyLogin("bbbbb", "key-b", "2026-01-01T00:00:00Z")
	cfg.ApplyAPIKeyLogin("aaaaa", "key-a", "2026-01-02T00:00:00Z")
	command, daemon := switchTestCommandWithDaemon(t)

	switched, err := switchWithStoredCredential(command, cfg, "bbbbb", "aaaaa")

	if !switched || err != nil {
		t.Fatalf("expected a switch, got switched=%v err=%v", switched, err)
	}
	assertHasCall(t, daemon.recorded(), "down")
	if cfg.AccountID != "bbbbb" || cfg.APIKey != "key-b" {
		t.Fatalf("active = %q with key %q", cfg.AccountID, cfg.APIKey)
	}
	assertHasCall(t, conductor.recorded(), "user-accounts")
	assertNoCall(t, conductor.recorded(), "device-auth")
}

// A key that lost its account still authenticates. The switch used to report success, and the next
// command was refused.
func TestAStoredAPIKeyThatLostItsAccountDoesNotSwitch(t *testing.T) {
	conductor := newFakeConductor(t)
	conductor.memberships = []string{"aaaaa"}
	cfg := membershipTestConfig(t, conductor.server.URL)
	cfg.ApplyAPIKeyLogin("bbbbb", "key-b", "2026-01-01T00:00:00Z")
	cfg.ApplyAPIKeyLogin("aaaaa", "key-a", "2026-01-02T00:00:00Z")

	switched, err := switchWithStoredCredential(switchTestCommand(), cfg, "bbbbb", "aaaaa")

	if !switched || err == nil || !strings.Contains(err.Error(), "no longer opens that account") {
		t.Fatalf("expected a clear refusal, got switched=%v err=%v", switched, err)
	}
	if !strings.Contains(err.Error(), "runos account forget bbbbb --yes") {
		t.Errorf("the refusal must name the way forward, got %q", err)
	}
	if cfg.AccountID != "aaaaa" || cfg.APIKey != "key-a" {
		t.Fatalf("the refused switch changed the active account to %q (key %q)", cfg.AccountID, cfg.APIKey)
	}
	for _, account := range cfg.KnownAccounts {
		if account.Active != (account.AccountID == "aaaaa") {
			t.Errorf("the refused switch left %s with active=%v", account.AccountID, account.Active)
		}
	}
	if _, statErr := os.Stat(filepath.Join(os.Getenv("HOME"), ".runos", "config.json")); !os.IsNotExist(statErr) {
		t.Errorf("the refused switch wrote the config: %v", statErr)
	}
}

/*
Contract C-4, ruling R8-5: a typed credential's GET /user/accounts deliberately omits the accounts
lookup, and that is NOT "this credential is a member of no account". Before this story,
confirmMembership read the resulting empty list as a real answer and refused the switch with "no
longer a member", which would have blocked switching TO the very account a Personal Access Token or
Account API Key is scoped to.
*/
func TestASwitchToATypedCredentialsOwnAccountIsNotTreatedAsNonMember(t *testing.T) {
	conductor := newFakeConductor(t)
	conductor.membershipsOmitted = "typed_credential"
	cfg := membershipTestConfig(t, conductor.server.URL)
	cfg.ApplyAPIKeyLogin("aaaaa", "key-a", "2026-01-01T00:00:00Z")
	cfg.ApplyAPIKeyLogin("bbbbb", "key-b", "2026-01-02T00:00:00Z")
	command, daemon := switchTestCommandWithDaemon(t)

	switched, err := switchWithStoredCredential(command, cfg, "aaaaa", "bbbbb")

	if !switched || err != nil {
		t.Fatalf("expected a switch, not a membership refusal, got switched=%v err=%v", switched, err)
	}
	assertHasCall(t, daemon.recorded(), "down")
	if cfg.AccountID != "aaaaa" {
		t.Fatalf("active = %q, want aaaaa", cfg.AccountID)
	}
	if stderr := command.ErrOrStderr().(*bytes.Buffer).String(); !strings.Contains(stderr, "not shown for this credential type") {
		t.Errorf("the switch must say the list is not shown for this credential type, got %q", stderr)
	}
}

// Finding 1592: an omitted list never confirms a membership, so the switch goes to the browser and
// changes nothing.
func TestASignInWithAnOmittedListConfirmsNoMembership(t *testing.T) {
	conductor := newFakeConductor(t)
	conductor.membershipsOmitted = "typed_credential"
	writeConfig(t, conductor.server.URL, "aaaaa", true)
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}

	switched, err := switchWithStoredCredential(switchTestCommand(), cfg, "bbbbb", "aaaaa")

	if switched || err != nil || cfg.AccountID != "aaaaa" {
		t.Fatalf("switched=%v err=%v active=%q, want a deferral to the browser", switched, err, cfg.AccountID)
	}
}

// An unreadable list is not a refusal. Conductor still refuses a non-member on every request, and a
// conductor without the list has nothing to read.
func TestAnUnreadableMembershipListDoesNotBlockTheSwitch(t *testing.T) {
	conductor := newFakeConductor(t)
	conductor.membershipStatus = http.StatusNotFound
	cfg := membershipTestConfig(t, conductor.server.URL)
	cfg.ApplyAPIKeyLogin("bbbbb", "key-b", "2026-01-01T00:00:00Z")
	cfg.ApplyAPIKeyLogin("aaaaa", "key-a", "2026-01-02T00:00:00Z")
	command, daemon := switchTestCommandWithDaemon(t)

	switched, err := switchWithStoredCredential(command, cfg, "bbbbb", "aaaaa")

	if !switched || err != nil {
		t.Fatalf("expected a switch, got switched=%v err=%v", switched, err)
	}
	assertHasCall(t, daemon.recorded(), "down")
	if cfg.AccountID != "bbbbb" {
		t.Fatalf("active = %q, want bbbbb", cfg.AccountID)
	}
	if stderr := command.ErrOrStderr().(*bytes.Buffer).String(); !strings.Contains(stderr, "Could not confirm membership of bbbbb") {
		t.Errorf("the unconfirmed switch must say so, got %q", stderr)
	}
}

// An invite accepted after the sign-in is a membership this machine has never seen. Switching to it
// opened a browser only to land on the same person.
func TestAnAccountJoinedAfterSignInUsesTheCurrentSignIn(t *testing.T) {
	conductor := newFakeConductor(t)
	conductor.memberships = []string{"aaaaa", "ccccc"}
	writeConfig(t, conductor.server.URL, "aaaaa", true)
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	command, daemon := switchTestCommandWithDaemon(t)

	switched, err := switchWithStoredCredential(command, cfg, "ccccc", "aaaaa")

	if !switched || err != nil {
		t.Fatalf("expected a switch, got switched=%v err=%v", switched, err)
	}
	assertHasCall(t, daemon.recorded(), "down")
	if saved := readConfig(t); saved["account_id"] != "ccccc" || saved["roid"] == nil {
		t.Fatalf("saved account %v, sign-in %v", saved["account_id"], saved["roid"])
	}
	assertNoCall(t, conductor.recorded(), "device-auth")
	if got := countCalls(conductor.recorded(), "user-accounts"); got != 1 {
		t.Errorf("read the membership list %d times, want 1", got)
	}
	if out := command.OutOrStdout().(*bytes.Buffer).String(); !strings.Contains(out, "current sign-in") {
		t.Errorf("the switch must say which credential it used, got %q", out)
	}
}

// A sign-in goes to the first account of the person, unless the command asks for another one.
func TestABrowserSignInOpensTheRequestedMemberAccount(t *testing.T) {
	conductor := newFakeConductor(t)
	daemon := newFakeDaemon(t)
	signInWithTheBrowserAtOnce(t)
	writeConfig(t, conductor.server.URL, "", false)
	nameIdentityService(t, conductor.server.URL)
	conductor.memberships = []string{"aaaaa", "bbbbb", "ccccc"}
	command := switchTestCommand()
	_ = command.Flags().Set("socket", daemon.path)

	if err := authenticateAndSwitchAccount(command, "bbbbb"); err != nil {
		t.Fatalf("switch: %v", err)
	}

	if got := readConfig(t)["account_id"]; got != "bbbbb" {
		t.Fatalf("active account = %v, want the requested bbbbb", got)
	}
	if out := command.OutOrStdout().(*bytes.Buffer).String(); !strings.Contains(out, "Signed in as "+fakePerson) {
		t.Errorf("the switch must name the person who approved, got %q", out)
	}
}

// `runos account add` keeps the active account when its person is still a member of it. The output says
// so, and how to use another account.
func TestAccountAddSaysThatTheActiveAccountDidNotChange(t *testing.T) {
	conductor := newFakeConductor(t)
	daemon := newFakeDaemon(t)
	signInWithTheBrowserAtOnce(t)
	writeConfig(t, conductor.server.URL, "aaaaa", true)
	conductor.memberships = []string{"aaaaa", "bbbbb"}
	command := switchTestCommand()
	_ = command.Flags().Set("socket", daemon.path)

	if err := authenticateAndSwitchAccount(command, ""); err != nil {
		t.Fatalf("add: %v", err)
	}

	if out := command.OutOrStdout().(*bytes.Buffer).String(); !strings.Contains(out, "runos account switch <account-id>") {
		t.Errorf("the output must name the next step, got %q", out)
	}
}

// The person who approves may not be a member of the requested account. Then nothing changes: the
// sign-in that was there stays, and so does its account.
func TestABrowserSignInRefusesAnAccountThePersonIsNotAMemberOf(t *testing.T) {
	conductor := newFakeConductor(t)
	daemon := newFakeDaemon(t)
	signInWithTheBrowserAtOnce(t)
	writeConfig(t, conductor.server.URL, "aaaaa", true)
	before := readConfig(t)
	conductor.memberships = []string{"aaaaa"}
	command := switchTestCommand()
	_ = command.Flags().Set("socket", daemon.path)

	err := authenticateAndSwitchAccount(command, "zzzzz")

	var refused *notAMemberError
	if !errors.As(err, &refused) || !strings.Contains(err.Error(), "not a member of account zzzzz, but of aaaaa") {
		t.Fatalf("expected a membership refusal, got %v", err)
	}
	after := readConfig(t)
	if after["account_id"] != "aaaaa" || after["roid"].(map[string]any)["signed_in_at"] != before["roid"].(map[string]any)["signed_in_at"] {
		t.Fatalf("the refused switch changed the sign-in: account %v, record %v", after["account_id"], after["roid"])
	}
	assertNoCall(t, daemon.recorded(), "down")
}

// After `runos login` a switch to any account of the person needs no browser.
func TestAfterLoginASwitchNeedsNoBrowser(t *testing.T) {
	conductor := newFakeConductor(t)
	daemon := newFakeDaemon(t)
	writeConfig(t, conductor.server.URL, "", false)
	nameIdentityService(t, conductor.server.URL)
	conductor.memberships = []string{"aaaaa", "bbbbb"}
	if err := runLogin(newLoginTestCommand(daemon.path), nil); err != nil {
		t.Fatalf("login: %v", err)
	}
	if got := readConfig(t)["account_id"]; got != "aaaaa" {
		t.Fatalf("login landed on %v, want aaaaa", got)
	}
	command := switchTestCommand()
	_ = command.Flags().Set("socket", daemon.path)

	if err := authenticateAndSwitchAccount(command, "bbbbb"); err != nil {
		t.Fatalf("switch: %v", err)
	}

	if got := readConfig(t)["account_id"]; got != "bbbbb" {
		t.Fatalf("active account = %v, want bbbbb", got)
	}
	if got := countCalls(conductor.recorded(), "device-auth initiate"); got != 1 {
		t.Errorf("%d browser sign-ins, want only the one of the login", got)
	}
}
