package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const retiredProfile = `{
  "env": "dev", "console_url": "https://console.example.com", "conductor_url": "https://api.example.com",
  "account_id": "aaaaa", "default_cluster_id": "c1", "refresh_token": "OLD-TOKEN", "signed_in_at": "2026-01-01T00:00:00Z",
  "firebase": {"api_key": "OLD-KEY", "auth_domain": "d", "project_id": "p"},
  "known_accounts": [
    {"account_id": "aaaaa", "added_at": "2026-01-01T00:00:00Z", "active": true, "refresh_token": "OLD-TOKEN", "firebase": {"api_key": "OLD-KEY"}},
    {"account_id": "kkkkk", "added_at": "2026-01-01T00:00:00Z", "api_key": "KEPT-KEY"}
  ]
}`

func writeConfigFile(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("RUNOS_CONFIG_DIR", dir)
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestTheSignInOfAnOlderCLIOpensNothingAndLeavesTheFileAtTheNextSave(t *testing.T) {
	path := writeConfigFile(t, retiredProfile)
	for name, read := range map[string]func() (*Config, error){"Load": Load, "LoadLocal": LoadLocal} {
		cfg, err := read()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !cfg.HadRetiredSignIn() || cfg.HasRoidSignIn() || cfg.APIKey != "" {
			t.Fatalf("%s: retired sign-in seen %v, signed in %v, key %q", name, cfg.HadRetiredSignIn(), cfg.HasRoidSignIn(), cfg.APIKey)
		}
	}
	cfg, err := LoadLocal()
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, gone := range []string{"OLD-TOKEN", "OLD-KEY", "firebase"} {
		if strings.Contains(string(saved), gone) {
			t.Errorf("the saved file still holds %q", gone)
		}
	}
	// Everything that is not the old sign-in stays.
	for _, kept := range []string{"aaaaa", "c1", "KEPT-KEY", "https://api.example.com"} {
		if !strings.Contains(string(saved), kept) {
			t.Errorf("the saved file lost %q", kept)
		}
	}
}

func TestANewCredentialEndsTheNoteAboutTheOldSignIn(t *testing.T) {
	for name, apply := range map[string]func(*Config){
		"sign-in": func(c *Config) {
			c.ApplyRoidLogin("https://id.example.com", "p_alice", "aaaaa", "2026-01-02T00:00:00Z")
		},
		"API key": func(c *Config) { c.ApplyAPIKeyLogin("aaaaa", "key", "2026-01-02T00:00:00Z") },
		"logout":  func(c *Config) { c.ClearSession() },
	} {
		cfg, err := parseConfig([]byte(retiredProfile))
		if err != nil {
			t.Fatal(err)
		}
		if apply(cfg); cfg.HadRetiredSignIn() {
			t.Errorf("%s: the config still reports the old sign-in", name)
		}
	}
}

// An older CLI could record the choice of the old sign-in: an issuer the person chose, and empty.
func TestTheChoiceOfTheOldSignInEnds(t *testing.T) {
	const preset = `"env": "dev", "console_url": "https://console.example.com", "conductor_url": "https://api.example.com",
		"env_api_url": "https://api.example.com", "env_console_url": "https://console.example.com", "env_auth_issuer": "https://id.example.com"`
	for name, tc := range map[string]struct{ body, issuer string }{
		"on the URLs of the environment the issuer comes back": {`{` + preset + `, "auth_issuer_explicit": true}`, "https://id.example.com"},
		"on other URLs the issuer stays open": {
			`{"console_url": "https://console.other.example", "conductor_url": "https://api.other.example", "env_auth_issuer": "https://id.example.com", "auth_issuer_explicit": true}`, ""},
	} {
		cfg, err := parseConfig([]byte(tc.body))
		if err != nil {
			t.Fatal(err)
		}
		if cfg.AuthIssuer != tc.issuer || cfg.AuthIssuerExplicit {
			t.Errorf("%s: issuer %q, explicit %v", name, cfg.AuthIssuer, cfg.AuthIssuerExplicit)
		}
	}
	cfg, err := parseConfig([]byte(`{"auth_issuer": "https://id.mine.example", "auth_issuer_explicit": true}`))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AuthIssuer != "https://id.mine.example" || !cfg.AuthIssuerExplicit {
		t.Errorf("a chosen issuer changed: %q, explicit %v", cfg.AuthIssuer, cfg.AuthIssuerExplicit)
	}
}
