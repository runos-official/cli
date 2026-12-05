package backupfixture

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// OtherAccountID is the account that a second shell switches to. Cluster ids are unique only
// per account, so the other account can hold a cluster with ClusterID too.
const OtherAccountID = "acct2"

type hook struct {
	method, path string
	action       func()
}

// When runs action once, while the fake answers the first request with this method and path.
// The client waits for the answer, so action happens between two steps of the client.
func (c *Conductor) When(method, path string, action func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.hooks = append(c.hooks, hook{method, path, action})
}

// takeHooks removes and returns the actions that wait for this request. The caller holds mu.
func (c *Conductor) takeHooks(method, path string) []func() {
	var due []func()
	var waiting []hook
	for _, h := range c.hooks {
		if h.method == method && h.path == path {
			due = append(due, h.action)
		} else {
			waiting = append(waiting, h)
		}
	}
	c.hooks = waiting
	return due
}

// Lines returns every request but the manifest reads, one line each, in the order of arrival.
func (c *Conductor) Lines() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var lines []string
	for _, r := range c.requests {
		if strings.Contains(r.Path, "/cli/manifest") {
			continue
		}
		line := r.Method + " " + r.Path
		if r.RawQuery != "" {
			line += "?" + r.RawQuery
		}
		if r.Body != "" {
			line += " " + r.Body
		}
		lines = append(lines, line)
	}
	return lines
}

// SaveSignIn writes the saved config of home, as `runos login` in a second shell does. It
// reports with t.Error, because a hook of the fake runs outside the test goroutine.
func SaveSignIn(t *testing.T, home, accountID, apiURL string) {
	config := fmt.Sprintf(`{"account_id":%q,"default_cluster_id":%q,"api_key":"test-key","conductor_url":%q}`,
		accountID, ClusterID, apiURL)
	if err := os.WriteFile(filepath.Join(home, ".runos", "config.json"), []byte(config), 0o600); err != nil {
		t.Error(err)
	}
}

// SetupSwitchableHome is SetupHome for a test that changes the saved sign-in during a run: the
// account and the API address come from the saved config, not from the environment.
func (c *Conductor) SetupSwitchableHome(t *testing.T) string {
	t.Helper()
	home := c.SetupHome(t)
	t.Setenv("RUNOS_ACCOUNT_ID", "")
	t.Setenv("RUNOS_API_URL", "")
	return home
}
