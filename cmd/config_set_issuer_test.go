package cmd

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/config"
	"github.com/spf13/cobra"
)

const (
	setPresetIssuer  = "https://id.example.com"
	setDevAPI        = "https://api.dev.example.test"
	setDevConsole    = "https://console.dev.example.test"
	setDevIssuer     = "https://id.dev.example.test"
	setPresetConsole = "https://console.example.com"
	setPresetAPI     = "https://api.example.com"
)

// stubPresetProfile makes `config set` on a missing file write the default environment WITH its
// issuer and provenance, as config.InitFromRemote does.
func stubPresetProfile(t *testing.T) {
	t.Helper()
	orig := initDefaultConfig
	t.Cleanup(func() { initDefaultConfig = orig })
	initDefaultConfig = func() (*config.Config, error) {
		cfg := &config.Config{}
		cfg.ApplyEnvironment("prod", setPresetConsole, setPresetAPI)
		if err := cfg.ApplyEnvironmentAuth(config.RemoteAuth{Provider: config.AuthProviderRoid, Issuer: setPresetIssuer}); err != nil {
			return nil, err
		}
		return cfg, cfg.Save()
	}
}

func configSet(t *testing.T, key, value string) string {
	t.Helper()
	var err error
	out := captureStdout(t, func() { err = runConfigSet(&cobra.Command{}, []string{key, value}) })
	if err != nil {
		t.Fatalf("config set %s %s: %v", key, value, err)
	}
	return out
}

// A fresh profile starts on the default environment. Moving its URLs must not leave the default
// environment's issuer behind (FCR 3277).
func TestConfigSetURLsNeverLeaveTheDefaultEnvironmentsIssuer(t *testing.T) {
	isolateConfigEnv(t)
	stubPresetProfile(t)
	out := configSet(t, "api-url", setDevAPI)
	for _, want := range []string{"runos config set auth-issuer <issuer-url>", setPresetIssuer} {
		if !strings.Contains(out, want) {
			t.Fatalf("the notice %q does not say %q", out, want)
		}
	}
	configSet(t, "console-url", setDevConsole)
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AuthIssuer != "" {
		t.Fatalf("auth-issuer = %q after both URLs moved away from the default environment", cfg.AuthIssuer)
	}
	if cfg.GetEnv() != config.EnvCustom {
		t.Fatalf("env = %q, want custom", cfg.GetEnv())
	}
}

func TestConfigSetKeepsAnExplicitIssuerInEveryOrder(t *testing.T) {
	orders := [][]string{{"api-url", "console-url", "auth-issuer"}, {"auth-issuer", "api-url", "console-url"}, {"console-url", "auth-issuer", "api-url"}}
	values := map[string]string{"api-url": setDevAPI, "console-url": setDevConsole, "auth-issuer": setDevIssuer}
	for _, order := range orders {
		t.Run(strings.Join(order, ","), func(t *testing.T) {
			isolateConfigEnv(t)
			stubPresetProfile(t)
			for _, key := range order {
				configSet(t, key, values[key])
			}
			cfg, err := config.Load()
			if err != nil {
				t.Fatal(err)
			}
			if cfg.AuthIssuer != setDevIssuer || cfg.ConductorURL != setDevAPI || cfg.ConsoleURL != setDevConsole {
				t.Fatalf("api=%q console=%q issuer=%q", cfg.ConductorURL, cfg.ConsoleURL, cfg.AuthIssuer)
			}
			if mm := config.CheckEnvironmentConsistency(cfg, config.ConsistencyFull); mm != nil {
				t.Fatalf("a three-URL profile was refused: %v", mm)
			}
		})
	}
}

// The word that chose the old sign-in is not an issuer any more.
func TestConfigSetRefusesTheWordOfTheOldSignIn(t *testing.T) {
	isolateConfigEnv(t)
	stubPresetProfile(t)
	configSet(t, "cid", "cluster1")
	if err := runConfigSet(&cobra.Command{}, []string{"auth-issuer", "firebase"}); err == nil {
		t.Fatal("auth-issuer took a value that is no issuer URL")
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AuthIssuer != setPresetIssuer || cfg.AuthIssuerExplicit {
		t.Fatalf("issuer=%q explicit=%v, want the preset unchanged", cfg.AuthIssuer, cfg.AuthIssuerExplicit)
	}
}

func TestConfigHelpDocumentsTheIssuer(t *testing.T) {
	if !strings.Contains(configSetCmd.Long, "auth-issuer") {
		t.Fatalf("config set --help does not list auth-issuer:\n%s", configSetCmd.Long)
	}
	if !strings.Contains(configEnvCmd.Long, "runos config set auth-issuer <issuer-url>") {
		t.Fatalf("config env --help does not show auth-issuer in the custom-URL example:\n%s", configEnvCmd.Long)
	}
}

// writeLegacyProfile writes a profile as the 6c56f25 CLI did: no provenance fields.
func writeLegacyProfile(t *testing.T, home, console, api, issuer string) {
	t.Helper()
	body, err := json.Marshal(map[string]string{
		"env": "prod", "console_url": console, "conductor_url": api, "env_api_url": api, "auth_issuer": issuer,
	})
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(home, ".runos")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.json"), body, 0o600); err != nil {
		t.Fatal(err)
	}
}

func presetCatalogFixture() *config.RemoteConfig {
	return &config.RemoteConfig{Default: "prod", Environments: map[string]config.RemoteEnvironment{"prod": {
		Domains: config.RemoteDomains{Console: setPresetConsole, API: setPresetAPI},
		Auth:    config.RemoteAuth{Provider: config.AuthProviderRoid, Issuer: setPresetIssuer},
	}}}
}

// Upgrade (cluster 3538): a profile the 6c56f25 CLI wrote has no provenance. Its issuer is cleared
// only on affirmative evidence that the preset wrote it.
func TestConfigSetOnALegacyProfileNeedsAffirmativePresetEvidence(t *testing.T) {
	cases := []struct {
		name       string
		issuer     string
		catalog    *config.RemoteConfig
		catalogErr error
		wantIssuer string
		wantRecord string
		wantReads  int
	}{
		{"the preset issuer is cleared", setPresetIssuer, presetCatalogFixture(), nil, "", setPresetIssuer, 1},
		{"an explicit issuer set by the old CLI is kept", setDevIssuer, presetCatalogFixture(), nil, setDevIssuer, "", 1},
		{"an unreadable catalog keeps the issuer", setPresetIssuer, nil, errors.New("cdn down"), setPresetIssuer, "", 1},
		{"a legacy profile with no issuer reads nothing", "", presetCatalogFixture(), nil, "", "", 0},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			home := isolateConfigEnv(t)
			writeLegacyProfile(t, home, setPresetConsole, setPresetAPI, tt.issuer)
			reads := stubIssuerConfig(t, tt.catalog, tt.catalogErr)
			configSet(t, "api-url", setDevAPI)
			cfg, err := config.Load()
			if err != nil {
				t.Fatal(err)
			}
			if cfg.AuthIssuer != tt.wantIssuer || cfg.EnvAuthIssuer != tt.wantRecord {
				t.Fatalf("issuer=%q record=%q, want %q %q", cfg.AuthIssuer, cfg.EnvAuthIssuer, tt.wantIssuer, tt.wantRecord)
			}
			if *reads != tt.wantReads {
				t.Fatalf("the catalog was read %d times, want %d", *reads, tt.wantReads)
			}
		})
	}
}

// A profile with a recorded preset decides from its own record: config set stays offline.
func TestConfigSetOnAProfileWithProvenanceReadsNoCatalog(t *testing.T) {
	isolateConfigEnv(t)
	stubPresetProfile(t)
	reads := stubIssuerConfig(t, nil, errors.New("must not be read"))
	configSet(t, "api-url", setDevAPI)
	if *reads != 0 {
		t.Fatalf("config set read the catalog %d times", *reads)
	}
}

// FCR 727: other sessions read the same file, so the output names the URL that the new one
// replaces, and the variable that wins over it in this shell.
func TestConfigSetURLNamesTheReplacedURL(t *testing.T) {
	for key, urls := range map[string]struct{ variable, before, after string }{
		"api-url":     {"RUNOS_API_URL", setPresetAPI, setDevAPI},
		"console-url": {"CONSOLE_URL", setPresetConsole, setDevConsole},
	} {
		t.Run(key, func(t *testing.T) {
			isolateConfigEnv(t)
			stubPresetProfile(t)
			out := configSet(t, key, urls.after)
			if !strings.Contains(out, "Before: "+urls.before+"\n") || strings.Contains(out, urls.variable) {
				t.Errorf("output = %q, want the URL before", out)
			}
			if out = configSet(t, key, urls.after); strings.Contains(out, "Before:") {
				t.Errorf("output = %q for a value that did not change", out)
			}
			t.Setenv(urls.variable, urls.before)
			if out = configSet(t, key, urls.after); !strings.Contains(out, urls.variable+" is set, so commands in this shell still use "+urls.before) {
				t.Errorf("output = %q, want the variable that wins", out)
			}
		})
	}
}
