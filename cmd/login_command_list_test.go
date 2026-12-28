package cmd

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/runos-official/cli/internal/cache"
	"github.com/runos-official/cli/internal/config"
	"github.com/runos-official/cli/internal/manifest"
)

// FCR 1390: a refused check of the command list is kept for ten minutes. The new sign-in that
// ends the refusal must not wait for that.
func TestANewSignInReadsTheCommandListAgain(t *testing.T) {
	var version atomic.Value
	version.Store("1.0.0")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		served := version.Load().(string)
		switch {
		case served == "":
			respondJSON(w, http.StatusUnauthorized, `{"error":"Invalid token"}`)
		case strings.Contains(r.URL.Path, "version"):
			respondJSON(w, http.StatusOK, `{"version":"`+served+`"}`)
		default:
			respondJSON(w, http.StatusOK, `{"version":"`+served+`","commands":[]}`)
		}
	}))
	t.Cleanup(server.Close)
	writeConfig(t, server.URL, "acct1", false)
	t.Setenv("RUNOS_API_URL", "")
	t.Setenv("RUNOS_ACCOUNT_ID", "")
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	cfg.ApplyAPIKeyLogin("acct1", "test-key", time.Now().UTC().Format(time.RFC3339))
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	dir, err := config.Dir()
	if err != nil {
		t.Fatal(err)
	}
	loaded := func() string {
		m, err := manifest.NewLoader(server.URL, dir).Load()
		if err != nil {
			t.Fatal(err)
		}
		return m.Version
	}
	signIn := func() { captureStdout(t, func() { warmManifestCache(cfg) }) }

	signIn()
	if got := loaded(); got != "1.0.0" {
		t.Fatalf("setup: version = %q", got)
	}
	version.Store("")
	signIn() // refused, so the next commands do not ask for a while
	version.Store("2.0.0")
	signIn()
	if got := loaded(); got != "2.0.0" {
		t.Errorf("after a new sign-in: version = %q, want the list of the server, 2.0.0", got)
	}
}

// `account add` and `account switch` sign in through the browser too.
func TestABrowserSignInOfTheAccountCommandsEndsThePause(t *testing.T) {
	conductor := newFakeConductor(t)
	daemon := newFakeDaemon(t)
	signInWithTheBrowserAtOnce(t)
	writeConfig(t, conductor.server.URL, "", false)
	nameIdentityService(t, conductor.server.URL)
	conductor.signInAccount = "aaaaa"
	conductor.memberships = []string{"aaaaa"}
	dir, err := config.Dir()
	if err != nil {
		t.Fatal(err)
	}
	checks := cache.NewManager(dir)
	keys := []string{"manifest_version_check", "manifest_refused"}
	for _, key := range keys {
		if err := checks.Set(key, "1.0.0", time.Hour); err != nil {
			t.Fatal(err)
		}
	}
	command := switchTestCommand()
	_ = command.Flags().Set("socket", daemon.path)
	if err := authenticateAndSwitchAccount(command, ""); err != nil {
		t.Fatalf("account add: %v", err)
	}
	for _, key := range keys {
		if !checks.IsExpired(key) {
			t.Errorf("%s still holds the next command back", key)
		}
	}
}
