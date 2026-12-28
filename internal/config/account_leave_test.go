package config

import "testing"

func TestLeaveAccount(t *testing.T) {
	const t1, t2, t3 = "2026-01-01T00:00:00Z", "2026-01-02T00:00:00Z", "2026-01-03T00:00:00Z"
	const issuer = "https://id.example.com"
	// signedIn is a person on aaaaa, with an API key stored for kkkkk.
	signedIn := func() *Config {
		cfg := &Config{AuthIssuer: issuer}
		cfg.ApplyAPIKeyLogin("kkkkk", "pat-k", t1)
		cfg.ApplyRoidLogin(issuer, "p_alice", "aaaaa", t2)
		cfg.DefaultClusterID = "cluster1"
		return cfg
	}
	// withKey is the same machine on the API key of kkkkk.
	withKey := func() *Config {
		cfg := &Config{AuthIssuer: issuer}
		cfg.ApplyAPIKeyLogin("kkkkk", "pat-k", t1)
		cfg.DefaultClusterID = "cluster1"
		return cfg
	}
	// keyOverSignIn is a signed-in person who switched to the API key of kkkkk.
	keyOverSignIn := func() *Config {
		cfg := signedIn()
		cfg.ActivateStoredAccount("kkkkk", t2)
		return cfg
	}
	cases := []struct {
		name         string
		start        func() *Config
		left, def    string
		want         LeaveOutcome
		wantActive   string
		wantCluster  string
		wantSignedIn bool
	}{
		{"leaving a non-active account keeps the active one", signedIn, "bbbbb", "aaaaa", LeaveKeptActive, "aaaaa", "cluster1", true},
		{"leaving the active account moves the sign-in to the default account", signedIn, "aaaaa", "bbbbb", LeaveMovedToDefault, "bbbbb", "", true},
		{"no default account keeps the sign-in without an account", signedIn, "aaaaa", "", LeaveNoAccount, "", "", true},
		{"a default account equal to the left one is no default", signedIn, "aaaaa", "aaaaa", LeaveNoAccount, "", "", true},
		{"leaving an account with a stored API key keeps the active account", signedIn, "kkkkk", "aaaaa", LeaveKeptActive, "aaaaa", "cluster1", true},
		{"an API key opens only its own account", withKey, "kkkkk", "aaaaa", LeaveSignedOut, "", "", false},
		{"leaving the account of an API key goes on with the person's sign-in", keyOverSignIn, "kkkkk", "aaaaa", LeaveMovedToDefault, "aaaaa", "", true},
		{"leaving the account of an API key without a default account keeps the sign-in", keyOverSignIn, "kkkkk", "", LeaveNoAccount, "", "", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := tc.start()
			if got := cfg.LeaveAccount(tc.left, tc.def, t3); got != tc.want {
				t.Fatalf("outcome = %v, want %v", got, tc.want)
			}
			if cfg.AccountID != tc.wantActive || cfg.DefaultClusterID != tc.wantCluster || cfg.HasRoidSignIn() != tc.wantSignedIn || cfg.APIKey != "" {
				t.Fatalf("active = %q, cluster %q, signed in %v, key %q", cfg.AccountID, cfg.DefaultClusterID, cfg.HasRoidSignIn(), cfg.APIKey)
			}
			if !cfg.HasStoredCredential("kkkkk") {
				t.Error("the stored API key is gone")
			}
			for _, account := range cfg.KnownAccounts {
				if account.Active != (account.AccountID == tc.wantActive) {
					t.Errorf("%s active = %v", account.AccountID, account.Active)
				}
			}
		})
	}
}
