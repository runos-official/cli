package dynacmd

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/auth"
	"github.com/runos-official/cli/internal/config"
	"github.com/runos-official/cli/internal/manifest"
	"github.com/runos-official/cli/internal/signinfixture"
)

/*
`runos account leave` comes from the manifest. Conductor ends the person's membership, and the CLI
used to stop there: the left account stayed active, and the next command was refused. These tests
drive the real Execute against a stubbed conductor, which is the identity service too. Every id and
token below is a placeholder.
*/

const leavePerson = "p_fixture"

var accountLeaveCmd = manifest.Command{
	Command:  "account/leave",
	Endpoint: "/:aid/account/membership",
	Method:   http.MethodDelete,
	Input:    &manifest.Input{Fields: []manifest.Field{}},
	Output: &manifest.Output{Type: "object", Fields: []manifest.OutputField{
		{Name: "left"}, {Name: "defaultAccount"}, {Name: "remainingAccounts"},
	}},
}

// leaveStub answers the request for a fresh token and DELETE /<aid>/account/membership with body, and 404s
// anything else.
func leaveStub(t *testing.T, aid, body string) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/cli/token" {
			fmt.Fprint(w, `{"access_token":"at_fixture","refresh_token":"rt_fixture","expires_in":600}`)
			return
		}
		if r.Method != http.MethodDelete || r.URL.Path != "/"+aid+"/account/membership" {
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, `{"error":"no such route"}`)
			return
		}
		fmt.Fprint(w, body)
	}))
	t.Cleanup(srv.Close)
	return localhostURL(srv.URL)
}

// leaveEnv saves the config build produces under a throwaway home, and clears every environment
// variable the config getters prefer.
func leaveEnv(t *testing.T, apiURL string, build func(cfg *config.Config)) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("RUNOS_API_KEY", "")
	t.Setenv("RUNOS_ACCOUNT_ID", "")
	t.Setenv("RUNOS_CLUSTER_ID", "")
	t.Setenv("RUNOS_API_URL", "")
	cfg := &config.Config{ConductorURL: apiURL}
	build(cfg)
	if err := cfg.Save(); err != nil {
		t.Fatalf("save config: %v", err)
	}
}

// signInOn signs a person in on one account. The machine knows their other accounts.
func signInOn(t *testing.T, cfg *config.Config, active string, others ...string) {
	t.Helper()
	t.Setenv(auth.PassphraseEnvVar, "synthetic passphrase")
	signinfixture.StorePair(t, cfg.ConductorURL, leavePerson, "rt_fixture")
	for _, account := range others {
		cfg.RememberAccount(account, "2026-01-02T00:00:00Z")
	}
	cfg.AuthIssuer = cfg.ConductorURL
	cfg.ApplyRoidLogin(cfg.ConductorURL, leavePerson, active, "2026-01-03T00:00:00Z")
}

func runLeave(t *testing.T, apiURL string) (stdout, stderr string) {
	t.Helper()
	cmd := warnCmd(t, accountLeaveCmd, false, false)
	read := captureSplit(t)
	err := NewExecutor(apiURL).Execute(cmd, nil, accountLeaveCmd)
	stdout, stderr = read()
	if err != nil {
		t.Fatalf("Execute: %v (stderr %q)", err, stderr)
	}
	return stdout, stderr
}

func loadLeaveConfig(t *testing.T) *config.Config {
	t.Helper()
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	return cfg
}

func activeKnownAccounts(cfg *config.Config) []string {
	var active []string
	for _, account := range cfg.KnownAccounts {
		if account.Active {
			active = append(active, account.AccountID)
		}
	}
	return active
}

func TestLeavingTheActiveAccountMovesToTheDefaultAccount(t *testing.T) {
	apiURL := leaveStub(t, "aaaaa", `{"left":"aaaaa","defaultAccount":"bbbbb","remainingAccounts":1}`)
	leaveEnv(t, apiURL, func(cfg *config.Config) {
		signInOn(t, cfg, "aaaaa", "bbbbb")
		cfg.DefaultClusterID = "cluster1"
	})

	stdout, stderr := runLeave(t, apiURL)

	cfg := loadLeaveConfig(t)
	if cfg.AccountID != "bbbbb" || !cfg.HasRoidSignIn() || cfg.Roid.PersonID != leavePerson {
		t.Fatalf("active = %q with sign-in %+v, want bbbbb with the same sign-in", cfg.AccountID, cfg.Roid)
	}
	if got := activeKnownAccounts(cfg); len(got) != 1 || got[0] != "bbbbb" {
		t.Errorf("active known accounts = %v, want [bbbbb]", got)
	}
	// Cluster ids are account-scoped, so the left account's default cluster is guaranteed wrong.
	if cfg.DefaultClusterID != "" {
		t.Errorf("default cluster %q survived the account change", cfg.DefaultClusterID)
	}
	if !strings.Contains(stderr, "bbbbb") {
		t.Errorf("stderr does not name the new active account: %q", stderr)
	}
	if !strings.Contains(stdout, "left") {
		t.Errorf("the response body was not rendered: %q", stdout)
	}
}

// A sign-in belongs to the person, so leaving the last account does not end it. An API key of another
// account stays too.
func TestLeavingTheLastAccountKeepsTheSignIn(t *testing.T) {
	apiURL := leaveStub(t, "aaaaa", `{"left":"aaaaa","defaultAccount":null,"remainingAccounts":0}`)
	leaveEnv(t, apiURL, func(cfg *config.Config) {
		cfg.ApplyAPIKeyLogin("kkkkk", "pat-k", "2026-01-02T00:00:00Z")
		signInOn(t, cfg, "aaaaa")
		cfg.DefaultClusterID = "cluster1"
	})

	_, stderr := runLeave(t, apiURL)

	cfg := loadLeaveConfig(t)
	if cfg.AccountID != "" || cfg.DefaultClusterID != "" || !cfg.HasRoidSignIn() {
		t.Fatalf("account %q, cluster %q, sign-in %+v; want no account and the same sign-in", cfg.AccountID, cfg.DefaultClusterID, cfg.Roid)
	}
	if got := activeKnownAccounts(cfg); len(got) != 0 {
		t.Errorf("active known accounts = %v, want none", got)
	}
	if !cfg.HasStoredCredential("kkkkk") {
		t.Error("leaving an account threw away the API key of another one")
	}
	if !strings.Contains(stderr, "still signed in") || !strings.Contains(stderr, "runos account switch") {
		t.Errorf("stderr does not say what the person can do: %q", stderr)
	}
}

func TestLeavingTheAccountOfTheActiveAPIKeySignsOut(t *testing.T) {
	apiURL := leaveStub(t, "aaaaa", `{"left":"aaaaa","defaultAccount":"bbbbb","remainingAccounts":1}`)
	leaveEnv(t, apiURL, func(cfg *config.Config) {
		cfg.ApplyAPIKeyLogin("aaaaa", "pat-a", "2026-01-02T00:00:00Z")
		cfg.DefaultClusterID = "cluster1"
	})

	_, stderr := runLeave(t, apiURL)

	cfg := loadLeaveConfig(t)
	if cfg.AccountID != "" || cfg.APIKey != "" || cfg.DefaultClusterID != "" {
		t.Fatalf("still signed in: account %q, a key %v, cluster %q", cfg.AccountID, cfg.APIKey != "", cfg.DefaultClusterID)
	}
	if !strings.Contains(stderr, "runos login") {
		t.Errorf("stderr does not say the CLI signed out and how to sign in: %q", stderr)
	}
}

func TestLeavingAnAccountThatIsNotActiveKeepsTheActiveOne(t *testing.T) {
	apiURL := leaveStub(t, "bbbbb", `{"left":"bbbbb","defaultAccount":"aaaaa","remainingAccounts":1}`)
	leaveEnv(t, apiURL, func(cfg *config.Config) {
		signInOn(t, cfg, "aaaaa", "bbbbb")
		cfg.DefaultClusterID = "cluster1"
	})
	// RUNOS_ACCOUNT_ID addresses a request to an account the config is not on.
	t.Setenv("RUNOS_ACCOUNT_ID", "bbbbb")

	_, stderr := runLeave(t, apiURL)

	cfg := loadLeaveConfig(t)
	if cfg.AccountID != "aaaaa" || !cfg.HasRoidSignIn() || cfg.DefaultClusterID != "cluster1" {
		t.Fatalf("the active account changed: %q sign-in %+v cluster %q", cfg.AccountID, cfg.Roid, cfg.DefaultClusterID)
	}
	if strings.Contains(stderr, "runos login") {
		t.Errorf("leaving a non-active account reported a sign-out: %q", stderr)
	}
}
