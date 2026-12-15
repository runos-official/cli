package config

import (
	"strings"
	"testing"
)

// customProfile is a hand-built profile: the three URLs set by the person, the issuer explicit.
func customProfile(api, console, issuer string) *Config {
	c := &Config{Env: EnvCustom, ConductorURL: api, ConsoleURL: console, AuthIssuer: issuer, AuthIssuerExplicit: issuer != ""}
	return c
}

func TestEnvironmentConsistencyRefusesTheFourCases(t *testing.T) {
	cases := []struct {
		name    string
		apiEnv  string
		console string
		cfg     func(t *testing.T) *Config
		stage   ConsistencyStage
		want    MismatchCase
		fix     string
	}{
		{
			name: "a: an inherited issuer cleared by a custom URL",
			cfg: func(t *testing.T) *Config {
				c := presetConfig(t)
				c.SetAPIURL(provDevAPI, nil)
				c.SetConsoleURL(provDevConsole, nil)
				return c
			},
			stage: ConsistencyFull, want: MismatchClearedIssuer, fix: "runos config set auth-issuer",
		},
		{
			name: "b: an inherited issuer with RUNOS_API_URL elsewhere", apiEnv: provDevAPI,
			cfg:   func(t *testing.T) *Config { return presetConfig(t) },
			stage: ConsistencyLocal, want: MismatchOverride, fix: "RUNOS_API_URL",
		},
		{
			name: "b: an inherited issuer with CONSOLE_URL elsewhere", console: provDevConsole,
			cfg:   func(t *testing.T) *Config { return presetConfig(t) },
			stage: ConsistencyLocal, want: MismatchOverride, fix: "CONSOLE_URL",
		},
		{
			name: "c: a remote issuer of another environment than the URLs",
			cfg: func(t *testing.T) *Config {
				c := presetConfig(t)
				c.ConductorURL, c.ConsoleURL = provDevAPI, provDevConsole
				return c
			},
			stage: ConsistencyLocal, want: MismatchIssuer, fix: "runos config set auth-issuer",
		},
		{
			name: "c: an explicit remote issuer against loopback URLs",
			cfg: func(*testing.T) *Config {
				return customProfile("http://localhost:3025", "http://localhost:5177", provDevIssuer)
			},
			stage: ConsistencyLocal, want: MismatchIssuer, fix: "runos config set auth-issuer",
		},
		{
			name:  "c: only the console-url disagrees with the issuer",
			cfg:   func(*testing.T) *Config { return customProfile(provDevAPI, provPresetConsole, provDevIssuer) },
			stage: ConsistencyLocal, want: MismatchIssuer, fix: "console-url",
		},
		{
			name:  "d: remote api-url and console-url disagree under firebase",
			cfg:   func(*testing.T) *Config { return customProfile(provDevAPI, provPresetConsole, "") },
			stage: ConsistencyLocal, want: MismatchURLs, fix: "runos config set console-url",
		},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("RUNOS_API_URL", tt.apiEnv)
			t.Setenv("CONSOLE_URL", tt.console)
			mm := CheckEnvironmentConsistency(tt.cfg(t), tt.stage)
			if mm == nil {
				t.Fatal("the profile was accepted")
			}
			if mm.Case != tt.want {
				t.Fatalf("case = %q, want %q (%v)", mm.Case, tt.want, mm)
			}
			if !strings.Contains(mm.Fix, tt.fix) || !strings.Contains(mm.Error(), mm.Fix) {
				t.Fatalf("fix %q does not name %q, or Error() omits it", mm.Fix, tt.fix)
			}
			for _, url := range mm.URLs {
				if !strings.Contains(mm.Error(), url) {
					t.Fatalf("the message %q omits the conflicting URL %q", mm.Error(), url)
				}
			}
			if len(mm.URLs) == 0 {
				t.Fatal("a refusal that names no URL cannot be acted on")
			}
			if strings.Contains(mm.Error(), "config env") {
				t.Fatalf("the refusal advertises 'runos config env': %s", mm)
			}
		})
	}
}

// The local stage decides (b), (c) and (d) with no catalog, so it never reports (a). The full
// stage reports all four.
func TestTheLocalStageNeverReportsTheClearedIssuerCase(t *testing.T) {
	t.Setenv("RUNOS_API_URL", "")
	t.Setenv("CONSOLE_URL", "")
	c := presetConfig(t)
	c.SetAPIURL(provDevAPI, nil)
	c.SetConsoleURL(provDevConsole, nil)
	if mm := CheckEnvironmentConsistency(c, ConsistencyLocal); mm != nil {
		t.Fatalf("the local stage refused case %q before the catalog was read", mm.Case)
	}
	if mm := CheckEnvironmentConsistency(c, ConsistencyFull); mm == nil || mm.Case != MismatchClearedIssuer {
		t.Fatalf("the full stage = %v, want the cleared-issuer case", mm)
	}
}

func TestEnvironmentConsistencyAcceptsEveryValidProfile(t *testing.T) {
	cases := []struct {
		name string
		cfg  func(t *testing.T) *Config
	}{
		{"named preset", func(t *testing.T) *Config { return presetConfig(t) }},
		{"preset with no issuer (firebase)", func(*testing.T) *Config {
			c := &Config{}
			c.ApplyEnvironment("beta", "https://console.beta.example.test", "https://api.beta.example.test")
			return c
		}},
		{"three-URL custom profile", func(*testing.T) *Config { return customProfile(provDevAPI, provDevConsole, provDevIssuer) }},
		{"custom URLs and an explicit issuer set in the other order", func(t *testing.T) *Config {
			c := presetConfig(t)
			c.SetAuthIssuer(provDevIssuer)
			c.SetConsoleURL(provDevConsole, nil)
			c.SetAPIURL(provDevAPI, nil)
			return c
		}},
		{"explicit firebase with matching URLs", func(*testing.T) *Config { return customProfile(provDevAPI, provDevConsole, "") }},
		{"explicit firebase after clearing the issuer", func(t *testing.T) *Config {
			c := presetConfig(t)
			c.SetAPIURL(provDevAPI, nil)
			c.SetConsoleURL(provDevConsole, nil)
			c.SetAuthIssuer("firebase")
			return c
		}},
		{"loopback everything", func(*testing.T) *Config {
			return customProfile("http://localhost:3025", "http://localhost:5177", "http://localhost:8080")
		}},
		{"loopback urls with no issuer", func(*testing.T) *Config { return customProfile("http://127.0.0.1:3025", "http://127.0.0.1:5177", "") }},
		{"same parent with different ports", func(*testing.T) *Config {
			return customProfile("https://api.dev.example.test:8443", "https://console.dev.example.test", provDevIssuer)
		}},
		{"two-label hosts keep their whole name", func(*testing.T) *Config {
			return customProfile("https://example.test", "https://example.test", "https://example.test")
		}},
		{"empty config", func(*testing.T) *Config { return &Config{} }},
	}
	for _, tt := range cases {
		for _, stage := range []ConsistencyStage{ConsistencyLocal, ConsistencyFull} {
			t.Run(tt.name, func(t *testing.T) {
				t.Setenv("RUNOS_API_URL", "")
				t.Setenv("CONSOLE_URL", "")
				if mm := CheckEnvironmentConsistency(tt.cfg(t), stage); mm != nil {
					t.Fatalf("stage %d refused a valid profile: %v", stage, mm)
				}
			})
		}
	}
}

func TestEnvironmentConsistencyReadsTheEffectiveURLs(t *testing.T) {
	t.Run("an override equal to the stored URL is no override", func(t *testing.T) {
		t.Setenv("RUNOS_API_URL", provPresetAPI)
		t.Setenv("CONSOLE_URL", provPresetConsole)
		if mm := CheckEnvironmentConsistency(presetConfig(t), ConsistencyFull); mm != nil {
			t.Fatalf("refused: %v", mm)
		}
	})
	t.Run("an explicit issuer with an override of the same environment passes", func(t *testing.T) {
		t.Setenv("RUNOS_API_URL", "https://api2.dev.example.test")
		t.Setenv("CONSOLE_URL", "")
		if mm := CheckEnvironmentConsistency(customProfile(provDevAPI, provDevConsole, provDevIssuer), ConsistencyFull); mm != nil {
			t.Fatalf("refused: %v", mm)
		}
	})
	t.Run("an explicit issuer with an override of another environment is case c", func(t *testing.T) {
		t.Setenv("RUNOS_API_URL", provPresetAPI)
		t.Setenv("CONSOLE_URL", "")
		mm := CheckEnvironmentConsistency(customProfile(provDevAPI, provDevConsole, provDevIssuer), ConsistencyLocal)
		if mm == nil || mm.Case != MismatchIssuer {
			t.Fatalf("got %v", mm)
		}
	})
}

// A fix that edits the saved profile does nothing while the variable that sets the URL is in
// force, so the fix names the variable (finding 3581).
func TestTheFixActsOnTheSourceOfEachConflictingURL(t *testing.T) {
	cases := []struct {
		name          string
		apiEnv        string
		consoleEnv    string
		cfg           func() *Config
		want          []string
		mustNotAdvise []string
	}{
		{"d: both URLs come from variables", provDevAPI, provPresetConsole,
			func() *Config { return customProfile(provDevAPI, provDevConsole, "") },
			[]string{"unset RUNOS_API_URL", "unset CONSOLE_URL"}, []string{"config set api-url", "config set console-url"}},
		{"d: only the API URL comes from a variable", provDevAPI, "",
			func() *Config { return customProfile(provPresetAPI, provPresetConsole, "") },
			[]string{"unset RUNOS_API_URL", "runos config set console-url"}, []string{"config set api-url"}},
		{"c: an explicit issuer and an API URL variable of another environment", provPresetAPI, "",
			func() *Config { return customProfile(provDevAPI, provDevConsole, provDevIssuer) },
			[]string{"unset RUNOS_API_URL", "runos config set auth-issuer"}, []string{"config set api-url"}},
		{"c: only the saved console-url disagrees", "", "",
			func() *Config { return customProfile(provDevAPI, provPresetConsole, provDevIssuer) },
			[]string{"runos config set console-url"}, []string{"unset"}},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("RUNOS_API_URL", tt.apiEnv)
			t.Setenv("CONSOLE_URL", tt.consoleEnv)
			mm := CheckEnvironmentConsistency(tt.cfg(), ConsistencyLocal)
			if mm == nil {
				t.Fatal("accepted")
			}
			for _, want := range tt.want {
				if !strings.Contains(mm.Fix, want) {
					t.Errorf("fix %q does not say %q", mm.Fix, want)
				}
			}
			for _, bad := range tt.mustNotAdvise {
				if strings.Contains(mm.Fix, bad) {
					t.Errorf("fix %q advises %q, which the variable overrides", mm.Fix, bad)
				}
			}
		})
	}
}

func TestParentDomain(t *testing.T) {
	cases := map[string]string{
		"https://console.example.com":       "example.com",
		"https://console.dev.example.com":   "dev.example.com",
		"https://example.com":               "example.com",
		"https://API.Dev.Example.com:8443":  "dev.example.com",
		"https://192.0.2.10":                "192.0.2.10",
		"https://[2001:db8::1]:8443":        "2001:db8::1",
		"https://a.b.c.example.test/a/path": "b.c.example.test",
	}
	for raw, want := range cases {
		if got := parentDomain(raw); got != want {
			t.Errorf("parentDomain(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestApprovalOriginFixNamesConsoleURLWhenAVariableSetsIt(t *testing.T) {
	t.Setenv("CONSOLE_URL", "https://console.dev.example.test")
	mm := CheckApprovalOrigin(provDevIssuer, "https://console.dev.example.test", provPresetConsole+"/device")
	if mm == nil || !strings.Contains(mm.Fix, "unset CONSOLE_URL") || strings.Contains(mm.Fix, "config set console-url") {
		t.Fatalf("fix = %v", mm)
	}
}

func TestApprovalOrigin(t *testing.T) {
	const console = "https://console.dev.example.test"
	cases := []struct {
		name    string
		issuer  string
		console string
		links   []string
		refuse  bool
	}{
		{"same origin", provDevIssuer, console, []string{console + "/device", console + "/device?user_code=ABCD"}, false},
		{"default port and case are the same origin", provDevIssuer, console, []string{"HTTPS://Console.Dev.Example.test:443/device"}, false},
		{"another environment's origin", provDevIssuer, console, []string{provPresetConsole + "/device"}, true},
		{"only the complete link differs", provDevIssuer, console, []string{console + "/device", provPresetConsole + "/device?user_code=ABCD"}, true},
		{"another port", provDevIssuer, console, []string{console + ":8443/device"}, true},
		{"plain http against an https console", provDevIssuer, console, []string{"http://console.dev.example.test/device"}, true},
		{"a link with no host", provDevIssuer, console, []string{"/device"}, true},
		{"empty links are not judged", provDevIssuer, console, []string{"", ""}, false},
		{"loopback console is not judged", provDevIssuer, "http://localhost:5177", []string{provPresetConsole + "/device"}, false},
		{"loopback issuer is not judged", "http://localhost:8080", console, []string{provPresetConsole + "/device"}, false},
		{"firebase is not judged", "", console, []string{provPresetConsole + "/device"}, false},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			mm := CheckApprovalOrigin(tt.issuer, tt.console, tt.links...)
			if (mm != nil) != tt.refuse {
				t.Fatalf("refusal = %v, want %v (%v)", mm, tt.refuse, mm)
			}
			if mm != nil && (mm.Case != MismatchApprovalOrigin || mm.Fix == "" || strings.Contains(mm.Error(), "config env")) {
				t.Fatalf("case %q fix %q", mm.Case, mm.Fix)
			}
		})
	}
}
