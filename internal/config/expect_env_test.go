package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckExpectedEnv(t *testing.T) {
	named := func(name string) *Config {
		c := &Config{}
		c.ApplyEnvironment(name, "https://console."+name+".example.com", "https://api."+name+".example.com")
		return c
	}
	byHand := named("beta")
	byHand.SetAPIURL("https://api.prod.example.com", nil)
	// Written before the addresses were recorded: the label can be a memory.
	oldLabel := &Config{Env: "beta", ConsoleURL: "https://console.prod.example.com", ConductorURL: "https://api.prod.example.com"}

	// The same for the sign-in service: nobody chose it, and nothing records that it belongs to beta.
	oldIssuer := named("beta")
	oldIssuer.AuthIssuer = "https://id.prod.example.com"

	tests := []struct {
		name   string
		want   string // RUNOS_EXPECT_ENV
		unset  bool
		cfg    *Config // nil: no config file
		raw    string  // config file content instead of cfg
		vars   map[string]string
		refuse string // part of the refusal, "" for none
		noCfg  bool
	}{
		{name: "not set, other environment", unset: true, cfg: named("prod")},
		{name: "not set, no config", unset: true},
		{name: "not set, broken config", unset: true, raw: "{"},
		{name: "same environment", want: "beta", cfg: named("beta")},
		{name: "case and spaces", want: " Beta ", cfg: named("beta")},
		{name: "production expected and in force", want: "prod", cfg: named("prod")},
		{name: "other environment", want: "beta", cfg: named("prod"), refuse: `would use "prod"`},
		{name: "no config", want: "beta", refuse: "has no configuration", noCfg: true},
		{name: "no config but a key, as in CI", want: "beta", vars: map[string]string{"RUNOS_API_KEY": "k"}, refuse: "has no configuration", noCfg: true},
		{name: "no config and an address", want: "beta", vars: map[string]string{"RUNOS_API_URL": "https://api.prod.example.com"}, refuse: `would use "custom"`},
		{name: "address set by hand", want: "beta", cfg: byHand, refuse: `would use "custom"`},
		{name: "address from the shell", want: "beta", cfg: named("beta"), vars: map[string]string{"RUNOS_API_URL": "https://api.prod.example.com"}, refuse: `would use "custom"`},
		{name: "Console address from the shell", want: "beta", cfg: named("beta"), vars: map[string]string{"CONSOLE_URL": "https://console.prod.example.com"}, refuse: `would use "custom"`},
		{name: "same address from the shell", want: "beta", cfg: named("beta"), vars: map[string]string{"RUNOS_API_URL": "https://api.beta.example.com"}},
		{name: "old label beside the address of production", want: "beta", cfg: oldLabel, refuse: "does not record which addresses"},
		{name: "sign-in service without a record", want: "beta", cfg: oldIssuer, refuse: "does not record which addresses"},
		{name: "set by hand and expected", want: "custom", cfg: byHand},
		{name: "broken config", want: "beta", raw: "{", refuse: "can not be read"},
		{name: "empty", want: " ", cfg: named("beta"), refuse: "set but empty"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("RUNOS_CONFIG_DIR", dir)
			for _, k := range []string{"RUNOS_API_KEY", "RUNOS_API_URL", "CONSOLE_URL"} {
				t.Setenv(k, tc.vars[k])
			}
			t.Setenv(ExpectEnvVar, tc.want)
			if tc.unset {
				os.Unsetenv(ExpectEnvVar)
			}
			if tc.cfg != nil {
				if err := tc.cfg.Save(); err != nil {
					t.Fatal(err)
				}
			}
			if tc.raw != "" {
				if err := os.WriteFile(filepath.Join(dir, configFileName), []byte(tc.raw), 0o600); err != nil {
					t.Fatal(err)
				}
			}

			err := CheckExpectedEnv()
			if tc.refuse == "" {
				if err != nil {
					t.Fatalf("refused: %v", err)
				}
				return
			}
			var refusal *UnexpectedEnv
			if !errors.As(err, &refusal) || !strings.Contains(err.Error(), tc.refuse) {
				t.Fatalf("got %v, want a refusal with %q", err, tc.refuse)
			}
			if refusal.NoConfig != tc.noCfg {
				t.Errorf("NoConfig = %v, want %v", refusal.NoConfig, tc.noCfg)
			}
		})
	}
}
