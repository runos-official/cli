package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/runos-official/cli/internal/config"
	"github.com/runos-official/cli/internal/roidauth"
	"github.com/spf13/cobra"
)

// These tests run the real `runos login` entry point against a local network: every request the
// process makes is answered by a handler registered for its destination host, and counted. The
// catalog read, the issuer discovery check and the Roid and Conductor clients are all real.
// FCR 3277 requires zero requests to an issuer and to Conductor auth endpoints for a mixed profile.

const (
	gateCDNHost     = "runoscdn.com"
	gatePresetCons  = "https://console.example.com"
	gatePresetAPI   = "https://api.example.com"
	gatePresetIss   = "https://id.example.com"
	gateDevConsole  = "https://console.dev.example.test"
	gateDevAPI      = "https://api.dev.example.test"
	gateDevIssuer   = "https://id.dev.example.test"
	gateIssuerHosts = "id.example.com id.dev.example.test"
	gateAuthHosts   = "api.example.com api.dev.example.test"
)

type localNet struct {
	mu       sync.Mutex
	handlers map[string]http.Handler
	paths    map[string][]string
}

func (n *localNet) RoundTrip(req *http.Request) (*http.Response, error) {
	host := req.URL.Hostname()
	n.mu.Lock()
	n.paths[host] = append(n.paths[host], req.URL.Path)
	h := n.handlers[host]
	n.mu.Unlock()
	if h == nil {
		return nil, fmt.Errorf("no route to %s", host)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Result(), nil
}

func (n *localNet) count(hosts string) int {
	n.mu.Lock()
	defer n.mu.Unlock()
	total := 0
	for _, host := range strings.Fields(hosts) {
		total += len(n.paths[host])
	}
	return total
}

func (n *localNet) saw(host, path string) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, p := range n.paths[host] {
		if p == path {
			return true
		}
	}
	return false
}

// gateCatalog serves the production entry and, when devAuth is not empty, a "dev" entry with the
// dev URLs. devAuth "roid" gives the dev entry its issuer; "firebase" gives it no auth block.
func gateCatalog(devAuth string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		envs := map[string]any{"prod": map[string]any{
			"domains": map[string]string{"console": gatePresetCons, "api": gatePresetAPI},
			"auth":    map[string]string{"provider": "roid", "issuer": gatePresetIss},
		}}
		if devAuth != "" {
			dev := map[string]any{"domains": map[string]string{"console": gateDevConsole, "api": gateDevAPI}}
			if devAuth == "roid" {
				dev["auth"] = map[string]string{"provider": "roid", "issuer": gateDevIssuer}
			}
			envs["dev"] = dev
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"default": "prod", "environments": envs})
	})
}

// gateIssuer answers discovery for its own origin and the device authorize call with a link on
// verificationOrigin. /device/token answers access_denied, which ends the sign-in.
func gateIssuer(origin, verificationOrigin string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case roidauth.DiscoveryPath:
			_ = json.NewEncoder(w).Encode(map[string]any{"issuer": origin, "device_authorization_endpoint": origin + "/device/authorize"})
		case "/device/authorize":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"device_code": "dc-example", "user_code": "ABCD-EFGH", "expires_in": 600, "interval": 5,
				"verification_uri":          verificationOrigin + "/device",
				"verification_uri_complete": verificationOrigin + "/device?user_code=ABCD-EFGH",
			})
		default:
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"access_denied"}`))
		}
	})
}

func stopHere() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "stop here", http.StatusServiceUnavailable)
	})
}

func gateNetwork(t *testing.T, extra map[string]http.Handler) *localNet {
	t.Helper()
	n := &localNet{handlers: map[string]http.Handler{
		gateCDNHost:                gateCatalog(""),
		"id.example.com":           gateIssuer(gatePresetIss, gatePresetCons),
		"id.dev.example.test":      gateIssuer(gateDevIssuer, gateDevConsole),
		"api.example.com":          stopHere(),
		"api.dev.example.test":     stopHere(),
		"console.example.com":      stopHere(),
		"console.dev.example.test": stopHere(),
	}, paths: map[string][]string{}}
	for host, h := range extra {
		n.handlers[host] = h
	}
	previous, previousFetch := http.DefaultTransport, fetchCDNConfig
	http.DefaultTransport = n
	// The suite stubs the catalog fetch in an init(). These tests count requests through the real
	// catalog read, so they put the real one back.
	fetchCDNConfig = config.FetchRemoteConfigContext
	resetCDNConfigCache()
	t.Cleanup(func() { http.DefaultTransport, fetchCDNConfig = previous, previousFetch; resetCDNConfigCache() })
	t.Setenv("RUNOS_CREDENTIAL_PASSPHRASE", "test-only-passphrase")
	return n
}

// lastLoginCommand is the command the latest loginJSON ran, for what a test reads from it.
var lastLoginCommand *cobra.Command

// loginJSON is `runos login --json --no-browser`.
func loginJSON(t *testing.T) (events []signInEvent, err error) {
	t.Helper()
	cmd := &cobra.Command{}
	lastLoginCommand = cmd
	cmd.Flags().String("api-key", "", "")
	cmd.Flags().Bool("no-browser", true, "")
	cmd.Flags().Bool("json", true, "")
	cmd.Flags().String("socket", "", "")
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&bytes.Buffer{})
	err = runLogin(cmd, nil)
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		var e signInEvent
		if json.Unmarshal([]byte(line), &e) == nil && e.Event != "" {
			events = append(events, e)
		}
	}
	return events, err
}

func eventsNamed(events []signInEvent, name string) []signInEvent {
	var out []signInEvent
	for _, e := range events {
		if e.Event == name {
			out = append(out, e)
		}
	}
	return out
}

func savePreset(t *testing.T) *config.Config {
	t.Helper()
	cfg := &config.Config{}
	cfg.ApplyEnvironment("prod", gatePresetCons, gatePresetAPI)
	if err := cfg.ApplyEnvironmentAuth(config.RemoteAuth{Provider: config.AuthProviderRoid, Issuer: gatePresetIss}); err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestLoginRefusesAMixedProfileBeforeAnyIssuerOrConductorRequest(t *testing.T) {
	cases := []struct {
		name    string
		env     map[string]string
		prepare func(t *testing.T, home string) *config.Config
		reads   int // exact catalog reads
		url     string
	}{
		{"b: preset issuer, RUNOS_API_URL on another environment", map[string]string{"RUNOS_API_URL": gateDevAPI},
			func(t *testing.T, _ string) *config.Config { return savePreset(t) }, 0, gateDevAPI},
		{"b: preset issuer, CONSOLE_URL on another environment", map[string]string{"CONSOLE_URL": gateDevConsole},
			func(t *testing.T, _ string) *config.Config { return savePreset(t) }, 0, gateDevConsole},
		{"c: a config the 6c56f25 CLI wrote, dev URLs and the preset issuer", nil,
			func(t *testing.T, home string) *config.Config {
				writeLegacyProfile(t, home, gateDevConsole, gateDevAPI, gatePresetIss)
				return nil
			}, 0, gateDevAPI},
		{"c: URLs set by hand over a preset issuer", nil,
			func(t *testing.T, _ string) *config.Config {
				c := savePreset(t)
				c.ConductorURL, c.ConsoleURL = gateDevAPI, gateDevConsole
				return c
			}, 0, gateDevAPI},
		{"d: api-url and console-url of two environments, firebase", nil,
			func(t *testing.T, _ string) *config.Config {
				c := &config.Config{}
				c.ApplyEnvironment("beta", gatePresetCons, gateDevAPI)
				return c
			}, 0, gateDevAPI},
		{"a: custom URLs that the catalog does not list", nil,
			func(t *testing.T, _ string) *config.Config {
				c := savePreset(t)
				c.SetAPIURL(gateDevAPI, nil)
				c.SetConsoleURL(gateDevConsole, nil)
				return c
			}, 1, gateDevAPI},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			home := isolateConfigEnv(t)
			for k, v := range tt.env {
				t.Setenv(k, v)
			}
			if cfg := tt.prepare(t, home); cfg != nil {
				if err := cfg.Save(); err != nil {
					t.Fatal(err)
				}
			}
			before, _ := os.ReadFile(filepath.Join(home, ".runos", "config.json"))
			n := gateNetwork(t, nil)
			events, err := loginJSON(t)
			if err == nil {
				t.Fatal("login succeeded for a mixed profile")
			}
			failures := eventsNamed(events, "error")
			if len(failures) != 1 || failures[0].Reason != "environment_mismatch" {
				t.Fatalf("error events = %+v, want exactly one environment_mismatch", failures)
			}
			if !strings.Contains(failures[0].Message, tt.url) || !strings.Contains(failures[0].Message, "runos config set") && !strings.Contains(failures[0].Message, "unset") {
				t.Fatalf("message %q does not name the URL %s and the fix", failures[0].Message, tt.url)
			}
			if !strings.Contains(err.Error(), tt.url) {
				t.Fatalf("the returned error %q omits the URL, so the terminal user would not see it", err)
			}
			if len(eventsNamed(events, "device_code")) != 0 {
				t.Fatal("a device_code was emitted for a mixed profile")
			}
			if !lastLoginCommand.SilenceUsage {
				t.Fatal("the refusal prints the usage block after text that already names the fix")
			}
			if got := n.count(gateIssuerHosts); got != 0 {
				t.Fatalf("%d requests reached an issuer", got)
			}
			if got := n.count(gateAuthHosts + " console.example.com console.dev.example.test"); got != 0 {
				t.Fatalf("%d requests reached Conductor or a Console", got)
			}
			if got := n.count(gateCDNHost); got != tt.reads {
				t.Fatalf("%d catalog reads, want %d", got, tt.reads)
			}
			after, _ := os.ReadFile(filepath.Join(home, ".runos", "config.json"))
			if string(before) != string(after) {
				t.Fatalf("a refused login rewrote the profile:\nbefore %s\nafter  %s", before, after)
			}
		})
	}
}

// The plan edge: a legacy profile holds the preset URLs with an empty issuer, and CONSOLE_URL
// points within the same environment. The override settles it before the catalog can supply an
// inherited issuer: the catalog is not read, and the stored issuer does not change.
func TestLoginWithABlankLegacyIssuerAndAConsoleOverrideInheritsNothing(t *testing.T) {
	home := isolateConfigEnv(t)
	t.Setenv("CONSOLE_URL", "https://console2.example.com")
	writeLegacyProfile(t, home, gatePresetCons, gatePresetAPI, "")
	n := gateNetwork(t, nil)
	_, err := loginJSON(t)
	if err == nil {
		t.Fatal("expected the stand-in conductor to stop the sign-in")
	}
	if n.count(gateCDNHost) != 0 || n.count(gateIssuerHosts) != 0 {
		t.Fatalf("catalog reads=%d issuer requests=%d, want none: the override is custom, so nothing is inherited", n.count(gateCDNHost), n.count(gateIssuerHosts))
	}
	saved, err := config.LoadLocal()
	if err != nil || saved.AuthIssuer != "" {
		t.Fatalf("stored issuer = %q err=%v, want it unchanged (empty)", saved.AuthIssuer, err)
	}
}

func TestLoginStillWorksForEveryValidProfile(t *testing.T) {
	cases := []struct {
		name    string
		prepare func(t *testing.T, home string) *config.Config
		reached string // a host that must be reached
		path    string
	}{
		{"named preset", func(t *testing.T, _ string) *config.Config { return savePreset(t) }, "id.example.com", "/device/authorize"},
		{"three-URL custom profile, issuer set first", func(t *testing.T, _ string) *config.Config {
			c := savePreset(t)
			c.SetAuthIssuer(gateDevIssuer)
			c.SetConsoleURL(gateDevConsole, nil)
			c.SetAPIURL(gateDevAPI, nil)
			return c
		}, "id.dev.example.test", "/device/authorize"},
		{"three-URL custom profile, issuer set last", func(t *testing.T, _ string) *config.Config {
			c := savePreset(t)
			c.SetAPIURL(gateDevAPI, nil)
			c.SetConsoleURL(gateDevConsole, nil)
			c.SetAuthIssuer(gateDevIssuer)
			return c
		}, "id.dev.example.test", "/device/authorize"},
		{"a 6c56f25 profile with an explicit dev issuer", func(t *testing.T, home string) *config.Config {
			writeLegacyProfile(t, home, gateDevConsole, gateDevAPI, gateDevIssuer)
			return nil
		}, "id.dev.example.test", "/device/authorize"},
		{"explicit firebase with matching URLs", func(t *testing.T, _ string) *config.Config {
			c := savePreset(t)
			c.SetAPIURL(gateDevAPI, nil)
			c.SetConsoleURL(gateDevConsole, nil)
			c.SetAuthIssuer("firebase")
			return c
		}, "api.dev.example.test", "/auth/device/initiate"},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			home := isolateConfigEnv(t)
			if cfg := tt.prepare(t, home); cfg != nil {
				if err := cfg.Save(); err != nil {
					t.Fatal(err)
				}
			}
			n := gateNetwork(t, nil)
			events, _ := loginJSON(t)
			if failures := eventsNamed(events, "error"); len(failures) > 0 && failures[0].Reason == "environment_mismatch" {
				t.Fatalf("a valid profile was refused: %s", failures[0].Message)
			}
			if n.count(tt.reached) == 0 {
				t.Fatalf("login never reached %s (saw %v)", tt.reached, n.paths)
			}
			if tt.path != "" && !strings.HasSuffix(tt.path, "initiate") && !n.saw(tt.reached, tt.path) {
				t.Fatalf("%s never saw %s: %v", tt.reached, tt.path, n.paths[tt.reached])
			}
		})
	}
}

// Criterion 3: the issuer returns a link on another origin than the console-url. The sign-in stops
// before a device_code event, a browser, or one poll.
func TestLoginRefusesAnApprovalLinkOnAnotherOrigin(t *testing.T) {
	isolateConfigEnv(t)
	c := savePreset(t)
	c.SetAPIURL(gateDevAPI, nil)
	c.SetConsoleURL(gateDevConsole, nil)
	c.SetAuthIssuer(gateDevIssuer)
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	// The dev issuer answers with an approval link on the production Console.
	n := gateNetwork(t, map[string]http.Handler{"id.dev.example.test": gateIssuer(gateDevIssuer, gatePresetCons)})
	events, err := loginJSON(t)
	if err == nil {
		t.Fatal("login succeeded with a link on another origin")
	}
	failures := eventsNamed(events, "error")
	if len(failures) != 1 || failures[0].Reason != "environment_mismatch" {
		t.Fatalf("error events = %+v", failures)
	}
	if len(eventsNamed(events, "device_code")) != 0 || len(eventsNamed(events, "browser_opened")) != 0 {
		t.Fatalf("a code or browser was shown for a link on another origin: %+v", events)
	}
	if n.saw("id.dev.example.test", "/device/token") {
		t.Fatal("the token endpoint was polled for a device code that was never shown")
	}
	if strings.Contains(fmt.Sprint(events), "ABCD-EFGH") {
		t.Fatal("the user code leaked into the event stream")
	}
}

func TestLoginShowsTheCodeForALinkOnTheConsoleOrigin(t *testing.T) {
	isolateConfigEnv(t)
	c := savePreset(t)
	c.SetAPIURL(gateDevAPI, nil)
	c.SetConsoleURL(gateDevConsole, nil)
	c.SetAuthIssuer(gateDevIssuer)
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	gateNetwork(t, nil)
	events, _ := loginJSON(t)
	codes := eventsNamed(events, "device_code")
	if len(codes) != 1 || !strings.HasPrefix(codes[0].URL, gateDevConsole+"/") {
		t.Fatalf("device_code events = %+v, want one on the dev Console origin", codes)
	}
	for _, e := range events {
		if strings.Contains(e.URL, "console.example.com") {
			t.Fatalf("a production link appeared: %+v", e)
		}
	}
}

// clearedByURLSetters is a profile on the preset whose URLs were then moved to the dev URLs, so the
// preset issuer was cleared and the record of it stays.
func clearedByURLSetters(t *testing.T) *config.Config {
	t.Helper()
	c := savePreset(t)
	c.SetAPIURL(gateDevAPI, nil)
	c.SetConsoleURL(gateDevConsole, nil)
	return c
}

// Criterion 2: "catalog matches" still work. The URLs are exactly one catalog entry, so the refresh
// settles the cleared issuer and the full gate runs AFTER it (findings 3575 and 3583).
func TestLoginAcceptsAClearedProfileThatMatchesOneCatalogEntry(t *testing.T) {
	cases := []struct {
		name       string
		devAuth    string
		env        map[string]string
		reached    string
		notReached string
	}{
		{"the entry names an issuer", "roid", nil, "id.dev.example.test", "api.dev.example.test"},
		{"the entry names no issuer (Firebase)", "firebase", nil, "api.dev.example.test", "id.dev.example.test"},
		{"the entry names an issuer, variables equal the saved URLs", "roid",
			map[string]string{"RUNOS_API_URL": gateDevAPI, "CONSOLE_URL": gateDevConsole}, "id.dev.example.test", "api.dev.example.test"},
		{"the entry names no issuer, variables equal the saved URLs", "firebase",
			map[string]string{"RUNOS_API_URL": gateDevAPI, "CONSOLE_URL": gateDevConsole}, "api.dev.example.test", "id.dev.example.test"},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			isolateConfigEnv(t)
			for k, v := range tt.env {
				t.Setenv(k, v)
			}
			if err := clearedByURLSetters(t).Save(); err != nil {
				t.Fatal(err)
			}
			n := gateNetwork(t, map[string]http.Handler{gateCDNHost: gateCatalog(tt.devAuth)})
			events, _ := loginJSON(t)
			for _, e := range eventsNamed(events, "error") {
				if e.Reason == "environment_mismatch" {
					t.Fatalf("a profile that matches one catalog entry was refused: %s", e.Message)
				}
			}
			if got := n.count(gateCDNHost); got != 1 {
				t.Fatalf("%d catalog reads, want exactly one", got)
			}
			if tt.reached == "id.dev.example.test" {
				if !n.saw("id.dev.example.test", "/device/authorize") {
					t.Fatalf("the dev issuer never saw /device/authorize: %v", n.paths)
				}
			} else if n.count(tt.reached) == 0 {
				t.Fatalf("login never reached %s: %v", tt.reached, n.paths)
			}
			if n.count("id.example.com") != 0 || n.count(tt.notReached) != 0 {
				t.Fatalf("login reached a destination of another sign-in method: %v", n.paths)
			}
			saved, err := config.LoadLocal()
			if err != nil || saved.EnvAuthIssuer != map[string]string{"roid": gateDevIssuer, "firebase": ""}[tt.devAuth] || saved.Env != "dev" {
				t.Fatalf("saved profile env=%q record=%q err=%v, want the dev environment recorded", saved.Env, saved.EnvAuthIssuer, err)
			}
		})
	}
}

// A variable that changes the effective URL keeps the catalog out of it and the gate refuses.
func TestLoginRefusesAClearedProfileWhenAVariableChangesTheURL(t *testing.T) {
	isolateConfigEnv(t)
	t.Setenv("CONSOLE_URL", "https://console2.dev.example.test")
	if err := clearedByURLSetters(t).Save(); err != nil {
		t.Fatal(err)
	}
	n := gateNetwork(t, map[string]http.Handler{gateCDNHost: gateCatalog("roid")})
	events, err := loginJSON(t)
	if failures := eventsNamed(events, "error"); err == nil || len(failures) != 1 || failures[0].Reason != "environment_mismatch" {
		t.Fatalf("err=%v events=%+v", err, events)
	}
	if n.count(gateIssuerHosts) != 0 || n.count(gateAuthHosts) != 0 {
		t.Fatalf("a refused profile reached an issuer or Conductor: %v", n.paths)
	}
	if saved, _ := config.LoadLocal(); saved.AuthIssuer != "" {
		t.Fatalf("the refresh filled the issuer %q for a URL that a variable changed", saved.AuthIssuer)
	}
}

// Finding 3588: a variable equal to the saved URL of the retired environment must not let the move
// rewrite the profile. The move clears the sign-in, and the variable would then conflict with the
// profile it wrote, so the gate would refuse after the damage. Every check runs before the step.
func TestRetiredEnvironmentIsNotMovedWhileAURLVariableIsSet(t *testing.T) {
	for _, variable := range []struct{ name, value string }{
		{"RUNOS_API_URL", betaAPI},
		{"CONSOLE_URL", betaConsole},
	} {
		t.Run(variable.name, func(t *testing.T) {
			home := isolateConfigEnv(t)
			t.Setenv(variable.name, variable.value)
			if err := signedInOnBeta().Save(); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(home, ".runos", "config.json")
			before, _ := os.ReadFile(path)
			retirements := 0
			previous := prepareRetiredRoidSignIn
			prepareRetiredRoidSignIn = func(context.Context, *config.Config) (finishRetirement, error) {
				retirements++
				return nil, nil
			}
			t.Cleanup(func() { prepareRetiredRoidSignIn = previous })
			catalog := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(retiredCDN())
			})
			n := gateNetwork(t, map[string]http.Handler{
				gateCDNHost: catalog, "api.beta.example.com": stopHere(), "console.beta.example.com": stopHere(),
			})
			events, err := loginJSON(t)
			if err == nil {
				t.Fatal("expected the stand-in conductor to stop the sign-in")
			}
			for _, e := range eventsNamed(events, "error") {
				if e.Reason == "environment_mismatch" || e.Reason == "credential_store" {
					t.Fatalf("the profile was moved or refused: %+v", e)
				}
			}
			after, _ := os.ReadFile(path)
			if string(before) != string(after) {
				t.Fatalf("the saved profile changed:\nbefore %s\nafter  %s", before, after)
			}
			if retirements != 0 {
				t.Fatalf("the retirement of the recorded sign-in ran %d times", retirements)
			}
			if n.count("id.beta.example.com") != 0 || n.count("id.example.com") != 0 {
				t.Fatalf("an issuer was contacted: %v", n.paths)
			}
		})
	}
}
