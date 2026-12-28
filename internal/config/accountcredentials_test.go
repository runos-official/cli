package config

import "testing"

/*
Switching account must not throw away the API key of the one you left.

The config held ONE credential, so switching overwrote it, and every switch back meant entering it
again.
*/

func TestSwitchingBackKeepsTheFirstAccountsKey(t *testing.T) {
	cfg := &Config{}
	cfg.ApplyAPIKeyLogin("aaaaa", "key-a", "2026-01-01T00:00:00Z")
	cfg.ApplyAPIKeyLogin("bbbbb", "key-b", "2026-01-02T00:00:00Z")

	if !cfg.HasStoredCredential("aaaaa") {
		t.Fatal("the first account's key was thrown away by switching")
	}
	if !cfg.ActivateStoredAccount("aaaaa", "2026-01-03T00:00:00Z") {
		t.Fatal("switching back should not need the key again")
	}
	if cfg.AccountID != "aaaaa" || cfg.APIKey != "key-a" || cfg.SignedInAt != "2026-01-01T00:00:00Z" {
		t.Fatalf("wrong credential became active: %q %q %q", cfg.AccountID, cfg.APIKey, cfg.SignedInAt)
	}
	// And the account just left is still remembered, so this works both ways.
	if !cfg.HasStoredCredential("bbbbb") {
		t.Fatal("switching away threw the second account's key away")
	}
}

func TestActivateReportsFalseForAnAccountItCannotOpen(t *testing.T) {
	cfg := &Config{}
	cfg.RememberAccount("aaaaa", "2026-01-01T00:00:00Z")
	// Remembered, with nothing stored: the caller has to sign in.
	if cfg.ActivateStoredAccount("aaaaa", "2026-01-02T00:00:00Z") {
		t.Fatal("activated an account with no stored credential")
	}
	if cfg.ActivateStoredAccount("zzzzz", "2026-01-02T00:00:00Z") {
		t.Fatal("activated an account it has never heard of")
	}
}

// A personal access token is a deliberate per-account choice. A later sign-in becomes the active
// credential and leaves the stored key where it is.
func TestASignInKeepsAStoredAPIKey(t *testing.T) {
	cfg := &Config{AuthIssuer: "https://id.example.com"}
	cfg.ApplyAPIKeyLogin("aaaaa", "pat-a", "2026-01-01T00:00:00Z")
	cfg.ApplyRoidLogin("https://id.example.com", "p_alice", "aaaaa", "2026-01-02T00:00:00Z")

	if cfg.APIKey != "" || !cfg.HasRoidSignIn() {
		t.Fatalf("the sign-in is not the active credential: key %q", cfg.APIKey)
	}
	if !cfg.HasStoredCredential("aaaaa") {
		t.Fatal("the sign-in threw the stored key away")
	}
}

func TestLogoutClearsEveryStoredCredential(t *testing.T) {
	// `logout` means signed out. Leaving a usable credential behind for an
	// account somebody switched away from would let `account switch` sign them
	// back in without asking.
	cfg := &Config{}
	cfg.ApplyAPIKeyLogin("aaaaa", "key-a", "2026-01-01T00:00:00Z")
	cfg.ApplyAPIKeyLogin("bbbbb", "key-b", "2026-01-02T00:00:00Z")

	cfg.ClearSession()

	if cfg.HasStoredCredential("aaaaa") || cfg.HasStoredCredential("bbbbb") {
		t.Fatal("logout left a credential behind")
	}
	// The accounts themselves stay listed: forgetting them is `account forget`.
	if len(cfg.KnownAccounts) != 2 {
		t.Fatalf("logout forgot the accounts too: %d left", len(cfg.KnownAccounts))
	}
}

func TestForgettingAnAccountTakesItsCredential(t *testing.T) {
	cfg := &Config{}
	cfg.ApplyAPIKeyLogin("aaaaa", "key-a", "2026-01-01T00:00:00Z")
	if !cfg.ForgetAccount("aaaaa") {
		t.Fatal("forget reported nothing to do")
	}
	if cfg.HasStoredCredential("aaaaa") {
		t.Fatal("a forgotten account kept a usable credential")
	}
}

func TestActivatingADifferentAccountDropsTheDefaultCluster(t *testing.T) {
	// Cluster ids are scoped to an account, so one carried across a switch is
	// not stale, it is guaranteed wrong.
	cfg := &Config{}
	cfg.ApplyAPIKeyLogin("aaaaa", "key-a", "2026-01-01T00:00:00Z")
	cfg.ApplyAPIKeyLogin("bbbbb", "key-b", "2026-01-02T00:00:00Z")
	cfg.DefaultClusterID = "xyz"

	cfg.ActivateStoredAccount("aaaaa", "2026-01-03T00:00:00Z")

	if cfg.DefaultClusterID != "" {
		t.Fatalf("carried a default cluster across accounts: %q", cfg.DefaultClusterID)
	}
}

// Restoring from a plain struct copy left the account list changed, because the copy shared the
// backing array that activation rewrites in place.
func TestCloneSharesNoAccountState(t *testing.T) {
	cfg := &Config{}
	cfg.ApplyAPIKeyLogin("aaaaa", "key-a", "2026-01-01T00:00:00Z")
	cfg.ApplyAPIKeyLogin("bbbbb", "key-b", "2026-01-02T00:00:00Z")

	before := cfg.Clone()
	cfg.ActivateStoredAccount("aaaaa", "2026-01-03T00:00:00Z")
	*cfg = before

	for _, account := range cfg.KnownAccounts {
		if account.AccountID == "bbbbb" && !account.Active {
			t.Error("restoring the clone left bbbbb inactive")
		}
		if account.AccountID == "aaaaa" && (account.Active || account.LastUsedAt != "2026-01-01T00:00:00Z") {
			t.Errorf("restoring the clone kept the activation of aaaaa: %+v", account)
		}
	}
}
