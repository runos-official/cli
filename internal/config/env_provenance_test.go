package config

import (
	"encoding/json"
	"testing"
)

const (
	provPresetConsole = "https://console.example.com"
	provPresetAPI     = "https://api.example.com"
	provPresetIssuer  = "https://id.example.com"
	provDevConsole    = "https://console.dev.example.test"
	provDevAPI        = "https://api.dev.example.test"
	provDevIssuer     = "https://id.dev.example.test"
)

func presetCatalog() *RemoteConfig {
	return &RemoteConfig{
		Default: "prod",
		Environments: map[string]RemoteEnvironment{
			"prod": {
				Domains: RemoteDomains{Console: provPresetConsole, API: provPresetAPI},
				Auth:    RemoteAuth{Provider: AuthProviderRoid, Issuer: provPresetIssuer},
			},
		},
	}
}

func presetConfig(t *testing.T) *Config {
	t.Helper()
	c := &Config{}
	c.ApplyEnvironment("prod", provPresetConsole, provPresetAPI)
	if err := c.ApplyEnvironmentAuth(RemoteAuth{Provider: AuthProviderRoid, Issuer: provPresetIssuer}); err != nil {
		t.Fatal(err)
	}
	return c
}

func clearURLOverrides(t *testing.T) {
	t.Helper()
	t.Setenv("RUNOS_API_URL", "")
	t.Setenv("CONSOLE_URL", "")
}

func TestApplyEnvironmentRecordsThePresetProvenance(t *testing.T) {
	c := presetConfig(t)
	if c.EnvAPIURL != provPresetAPI || c.EnvConsoleURL != provPresetConsole || c.EnvAuthIssuer != provPresetIssuer {
		t.Fatalf("provenance = %q %q %q, want the preset values", c.EnvAPIURL, c.EnvConsoleURL, c.EnvAuthIssuer)
	}
	if c.AuthIssuerExplicit {
		t.Fatal("a preset issuer is inherited, not explicit")
	}
	if err := c.ApplyEnvironmentAuth(RemoteAuth{}); err != nil {
		t.Fatal(err)
	}
	if c.EnvAuthIssuer != "" || c.AuthIssuer != "" {
		t.Fatalf("a preset with no issuer left issuer=%q provenance=%q", c.AuthIssuer, c.EnvAuthIssuer)
	}
}

func TestApplyEnvironmentAuthEndsAnExplicitChoice(t *testing.T) {
	c := presetConfig(t)
	c.SetAuthIssuer("firebase")
	if !c.AuthIssuerExplicit || c.AuthIssuer != "" {
		t.Fatalf("explicit firebase = %v issuer %q", c.AuthIssuerExplicit, c.AuthIssuer)
	}
	if err := c.ApplyEnvironmentAuth(RemoteAuth{Provider: AuthProviderRoid, Issuer: provPresetIssuer}); err != nil {
		t.Fatal(err)
	}
	if c.AuthIssuerExplicit || c.AuthIssuer != provPresetIssuer {
		t.Fatalf("switching environment kept the explicit choice: explicit=%v issuer=%q", c.AuthIssuerExplicit, c.AuthIssuer)
	}
}

func TestURLSettersClearAnInheritedIssuerAndKeepAnExplicitOne(t *testing.T) {
	clearURLOverrides(t)
	cases := []struct {
		name       string
		set        func(c *Config) bool
		prepare    func(c *Config)
		wantIssuer string
		wantClear  bool
	}{
		{"api-url clears the inherited issuer", func(c *Config) bool { return c.SetAPIURL(provDevAPI, nil) }, nil, "", true},
		{"console-url clears the inherited issuer", func(c *Config) bool { return c.SetConsoleURL(provDevConsole, nil) }, nil, "", true},
		{"api-url keeps an explicit issuer", func(c *Config) bool { return c.SetAPIURL(provDevAPI, nil) }, func(c *Config) { c.SetAuthIssuer(provDevIssuer) }, provDevIssuer, false},
		{"console-url keeps an explicit issuer", func(c *Config) bool { return c.SetConsoleURL(provDevConsole, nil) }, func(c *Config) { c.SetAuthIssuer(provDevIssuer) }, provDevIssuer, false},
		{"the preset api-url changes nothing", func(c *Config) bool { return c.SetAPIURL(provPresetAPI, nil) }, nil, provPresetIssuer, false},
		{"the preset console-url changes nothing", func(c *Config) bool { return c.SetConsoleURL(provPresetConsole, nil) }, nil, provPresetIssuer, false},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			c := presetConfig(t)
			if tt.prepare != nil {
				tt.prepare(c)
			}
			cleared := tt.set(c)
			if c.AuthIssuer != tt.wantIssuer || cleared != tt.wantClear {
				t.Fatalf("issuer=%q cleared=%v, want %q %v", c.AuthIssuer, cleared, tt.wantIssuer, tt.wantClear)
			}
			if tt.wantClear && c.EnvAuthIssuer != provPresetIssuer {
				t.Fatalf("the cleared preset issuer is not kept as the record: %q", c.EnvAuthIssuer)
			}
		})
	}
}

// api-url, console-url and auth-issuer can be set in any order and end in the same state.
func TestTheThreeSettersEndInOneStateInAnyOrder(t *testing.T) {
	clearURLOverrides(t)
	steps := map[string]func(c *Config){
		"api":     func(c *Config) { c.SetAPIURL(provDevAPI, nil) },
		"console": func(c *Config) { c.SetConsoleURL(provDevConsole, nil) },
		"issuer":  func(c *Config) { c.SetAuthIssuer(provDevIssuer) },
	}
	orders := [][]string{
		{"api", "console", "issuer"}, {"api", "issuer", "console"}, {"console", "api", "issuer"},
		{"console", "issuer", "api"}, {"issuer", "api", "console"}, {"issuer", "console", "api"},
	}
	for _, order := range orders {
		c := presetConfig(t)
		for _, step := range order {
			steps[step](c)
		}
		if c.ConductorURL != provDevAPI || c.ConsoleURL != provDevConsole || c.AuthIssuer != provDevIssuer || !c.AuthIssuerExplicit {
			t.Errorf("order %v ended with api=%q console=%q issuer=%q explicit=%v", order, c.ConductorURL, c.ConsoleURL, c.AuthIssuer, c.AuthIssuerExplicit)
		}
		if got := c.GetEnv(); got != EnvCustom {
			t.Errorf("order %v: GetEnv() = %q, want custom", order, got)
		}
	}
}

func TestSetAuthIssuerStoresTheCanonicalIssuerOrFirebase(t *testing.T) {
	c := presetConfig(t)
	c.SetAuthIssuer(" HTTPS://ID.Dev.Example.test/ ")
	if c.AuthIssuer != provDevIssuer || !c.AuthIssuerExplicit {
		t.Fatalf("issuer=%q explicit=%v", c.AuthIssuer, c.AuthIssuerExplicit)
	}
	c.SetAuthIssuer("firebase")
	if c.AuthIssuer != "" || !c.AuthIssuerExplicit {
		t.Fatalf("firebase: issuer=%q explicit=%v", c.AuthIssuer, c.AuthIssuerExplicit)
	}
}

func TestGetEnvReportsCustomForEveryProvenanceMismatch(t *testing.T) {
	cases := []struct {
		name    string
		apiEnv  string
		console string
		mutate  func(c *Config)
		want    string
	}{
		{"untouched preset", "", "", func(*Config) {}, "prod"},
		{"RUNOS_API_URL differs", provDevAPI, "", func(*Config) {}, EnvCustom},
		{"RUNOS_API_URL equals the stored URL", provPresetAPI, "", func(*Config) {}, "prod"},
		{"CONSOLE_URL differs", "", provDevConsole, func(*Config) {}, EnvCustom},
		{"CONSOLE_URL equals the stored URL", "", provPresetConsole, func(*Config) {}, "prod"},
		{"stored console differs from the preset", "", "", func(c *Config) { c.ConsoleURL = provDevConsole }, EnvCustom},
		{"stored api differs from the preset", "", "", func(c *Config) { c.ConductorURL = provDevAPI }, EnvCustom},
		{"explicit issuer differs from the preset", "", "", func(c *Config) { c.SetAuthIssuer(provDevIssuer) }, EnvCustom},
		{"explicit firebase on a roid preset", "", "", func(c *Config) { c.SetAuthIssuer("firebase") }, EnvCustom},
		{"explicit issuer equals the preset", "", "", func(c *Config) { c.SetAuthIssuer(provPresetIssuer) }, "prod"},
		{"recorded issuer differs from the stored one", "", "", func(c *Config) { c.AuthIssuer = provDevIssuer }, EnvCustom},
		{"cleared inherited issuer", "", "", func(c *Config) { c.AuthIssuer = "" }, EnvCustom},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("RUNOS_API_URL", tt.apiEnv)
			t.Setenv("CONSOLE_URL", tt.console)
			c := presetConfig(t)
			tt.mutate(c)
			if got := c.GetEnv(); got != tt.want {
				t.Fatalf("GetEnv() = %q, want %q", got, tt.want)
			}
		})
	}
}

// A profile written by the 6c56f25 CLI has none of the provenance fields.
func legacyProfile(t *testing.T, issuer string) *Config {
	t.Helper()
	var c Config
	body := []byte(legacyProfileJSONFor(issuer))
	if err := json.Unmarshal(body, &c); err != nil {
		t.Fatal(err)
	}
	return &c
}

func legacyProfileJSONFor(issuer string) string {
	b, _ := json.Marshal(issuer)
	return `{"env":"prod","console_url":"` + provPresetConsole + `","conductor_url":"` + provPresetAPI + `","env_api_url":"` + provPresetAPI + `","auth_issuer":` + string(b) + `}`
}

func TestLegacyProfileLosesItsIssuerOnlyOnAffirmativePresetEvidence(t *testing.T) {
	clearURLOverrides(t)
	t.Run("the catalog preset issuer under its env label is cleared and recorded", func(t *testing.T) {
		c := legacyProfile(t, provPresetIssuer)
		if !c.SetAPIURL(provDevAPI, presetCatalog()) {
			t.Fatal("the preset issuer was kept")
		}
		if c.AuthIssuer != "" || c.EnvAuthIssuer != provPresetIssuer {
			t.Fatalf("issuer=%q record=%q", c.AuthIssuer, c.EnvAuthIssuer)
		}
	})
	t.Run("a different issuer is kept", func(t *testing.T) {
		c := legacyProfile(t, provDevIssuer)
		if c.SetAPIURL(provDevAPI, presetCatalog()) || c.AuthIssuer != provDevIssuer {
			t.Fatalf("an issuer that is not the preset's was cleared (issuer=%q)", c.AuthIssuer)
		}
	})
	t.Run("an unreadable catalog gives no evidence", func(t *testing.T) {
		c := legacyProfile(t, provPresetIssuer)
		if c.SetConsoleURL(provDevConsole, nil) || c.AuthIssuer != provPresetIssuer {
			t.Fatalf("a legacy issuer was cleared without catalog evidence (issuer=%q)", c.AuthIssuer)
		}
	})
	t.Run("a custom label matches the unique catalog entry by URL", func(t *testing.T) {
		c := legacyProfile(t, provPresetIssuer)
		c.Env = EnvCustom
		if !c.SetConsoleURL(provDevConsole, presetCatalog()) || c.AuthIssuer != "" {
			t.Fatalf("issuer=%q", c.AuthIssuer)
		}
	})
	t.Run("a custom label with URLs matching no entry keeps the issuer", func(t *testing.T) {
		c := legacyProfile(t, provPresetIssuer)
		c.Env = EnvCustom
		c.ConsoleURL = provDevConsole
		if c.SetAPIURL(provDevAPI, presetCatalog()) || c.AuthIssuer != provPresetIssuer {
			t.Fatalf("issuer=%q", c.AuthIssuer)
		}
	})
	t.Run("only a legacy profile with an issuer needs the catalog", func(t *testing.T) {
		if !legacyProfile(t, provPresetIssuer).NeedsCatalogToClearIssuer() {
			t.Fatal("a legacy profile with an issuer needs the catalog")
		}
		if legacyProfile(t, "").NeedsCatalogToClearIssuer() || presetConfig(t).NeedsCatalogToClearIssuer() {
			t.Fatal("a profile with no legacy issuer must not trigger a catalog read")
		}
		explicit := legacyProfile(t, provDevIssuer)
		explicit.AuthIssuerExplicit = true
		if explicit.NeedsCatalogToClearIssuer() {
			t.Fatal("an explicit issuer must not trigger a catalog read")
		}
	})
}

func TestLegacyProfileKeepsTodaysGetEnv(t *testing.T) {
	clearURLOverrides(t)
	c := legacyProfile(t, provPresetIssuer)
	if got := c.GetEnv(); got != "prod" {
		t.Fatalf("GetEnv() = %q, want the stored label", got)
	}
}
