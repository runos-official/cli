package cmd

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/runos-official/cli/internal/config"
)

// expectEnvWorld is a real runos binary with a configuration directory, and an API that counts what
// reaches it.
type expectEnvWorld struct {
	t       *testing.T
	binary  string
	dir     string
	hits    *atomic.Int32
	api     string
	catalog string
}

func newExpectEnvWorld(t *testing.T) *expectEnvWorld {
	t.Helper()
	w := &expectEnvWorld{t: t, binary: cursorGuardBinary(t), dir: t.TempDir(), hits: &atomic.Int32{}}
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		w.hits.Add(1)
		rw.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)
	w.api = srv.URL
	// The catalog replaces the CDN, so that no run of this test leaves the machine.
	entry := map[string]any{"domains": map[string]string{"console": srv.URL, "api": srv.URL}}
	raw, err := json.Marshal(map[string]any{"default": "prod", "environments": map[string]any{"prod": entry, "beta": entry}})
	if err != nil {
		t.Fatal(err)
	}
	w.catalog = filepath.Join(t.TempDir(), "catalog.json")
	if err := os.WriteFile(w.catalog, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return w
}

func (w *expectEnvWorld) configure(env string) {
	w.t.Helper()
	cfg := &config.Config{APIKey: "synthetic-key", AccountID: "acct"}
	cfg.ApplyEnvironment(env, w.api, w.api)
	w.t.Setenv("RUNOS_CONFIG_DIR", w.dir)
	if err := cfg.Save(); err != nil {
		w.t.Fatal(err)
	}
}

// files is the content of the configuration directory, so that a change of any file shows.
func (w *expectEnvWorld) files() string {
	w.t.Helper()
	var all strings.Builder
	entries, err := os.ReadDir(w.dir)
	if err != nil {
		w.t.Fatal(err)
	}
	for _, e := range entries {
		raw, err := os.ReadFile(filepath.Join(w.dir, e.Name()))
		if err != nil {
			w.t.Fatal(err)
		}
		all.WriteString(e.Name() + "\n" + string(raw) + "\n")
	}
	return all.String()
}

func (w *expectEnvWorld) run(expect string, args ...string) (exit int, stdout, stderr string) {
	w.t.Helper()
	c := exec.Command(w.binary, args...)
	c.Dir = w.t.TempDir()
	c.Stdin = strings.NewReader(`{"mcp_server_name":"runos-write","tool_input":{}}`)
	c.Env = []string{"HOME=" + w.t.TempDir(), "PATH=" + os.Getenv("PATH"), "RUNOS_CONFIG_DIR=" + w.dir, "RUNOS_ENVIRONMENTS_FILE=" + w.catalog}
	if key := os.Getenv("RUNOS_API_KEY"); key != "" {
		c.Env = append(c.Env, "RUNOS_API_KEY="+key)
	}
	if expect != "" {
		c.Env = append(c.Env, "RUNOS_EXPECT_ENV="+expect)
	}
	var out, errOut bytes.Buffer
	c.Stdout, c.Stderr = &out, &errOut
	err := c.Run()
	if _, isExit := err.(*exec.ExitError); err != nil && !isExit {
		w.t.Fatal(err)
	}
	return c.ProcessState.ExitCode(), out.String(), errOut.String()
}

// The step that selects the beta configuration failed, so the command has the one of production.
func TestExpectedEnvRefusesBeforeAnyRequest(t *testing.T) {
	w := newExpectEnvWorld(t)
	w.configure("prod")
	before := w.files()
	noDaemon := filepath.Join(t.TempDir(), "missing.sock")
	for _, line := range []string{
		"", "apps list", "apps delete app1", "apps --help", "deploy", "login --api-key k --account-id acct --socket " + noDaemon, "logout --socket " + noDaemon,
		"manifest update", "whoami", "update", "mcp serve", "kube credential --cluster c1", "no-such-command", "--cid c1 apps list",
		"config env beta", "config set api-url " + w.api, "config set cid abc123", "config --help env beta",
	} {
		t.Run(line, func(t *testing.T) {
			w.t = t
			exit, _, stderr := w.run("beta", strings.Fields(line)...)
			if exit != 1 || !strings.Contains(stderr, `RUNOS_EXPECT_ENV is "beta", but the CLI would use "prod"`) {
				t.Errorf("exit %d, stderr %q", exit, stderr)
			}
			if n := w.hits.Swap(0); n != 0 {
				t.Errorf("%d requests reached the API", n)
			}
			if after := w.files(); after != before {
				t.Errorf("the configuration changed to\n%s", after)
			}
		})
	}
}

func TestExpectedEnvAllowsWhatHelpsToRepairTheShell(t *testing.T) {
	w := newExpectEnvWorld(t)
	w.configure("prod")
	before := w.files()
	for line, want := range map[string]string{
		"help": "", "--help": "", "version": "", "-v": "", "--version": "", "config": "", "config get": "prod", "config get env": "prod",
		"config env": "prod (current)", "config --help": "RUNOS_EXPECT_ENV", "mcp cursor-guard": `"ask"`,
		// These fail. What explains a failure can call the API and write the command list.
		"version --json": "", "help --nope": "", "config get --nope": "", "config get no-such-key": "", "help no-such-command": "",
	} {
		t.Run(line, func(t *testing.T) {
			w.t = t
			exit, stdout, stderr := w.run("beta", strings.Fields(line)...)
			if strings.Contains(stderr, "RUNOS_EXPECT_ENV is") || !strings.Contains(stdout, want) {
				t.Errorf("exit %d, stdout %q, stderr %q", exit, stdout, stderr)
			}
			if n := w.hits.Swap(0); n != 0 {
				t.Errorf("%d requests reached the API", n)
			}
			if after := w.files(); after != before {
				t.Errorf("the configuration changed to\n%s", after)
			}
		})
	}
}

// An empty directory gave the default environment before, also to a sign-in with a key, which then
// went to production.
func TestExpectedEnvWithoutAConfiguration(t *testing.T) {
	w := newExpectEnvWorld(t)
	exit, _, stderr := w.run("beta", "login", "--api-key", "synthetic-key", "--account-id", "acct")
	if exit != 1 || !strings.Contains(stderr, "has no configuration") {
		t.Errorf("exit %d, stderr %q", exit, stderr)
	}
	if n, files := w.hits.Load(), w.files(); n != 0 || files != "" {
		t.Errorf("%d requests, files %q", n, files)
	}
	if exit, _, stderr := w.run("beta", "config", "env", "beta"); exit != 0 {
		t.Fatalf("a new directory can not be set up: exit %d, stderr %q", exit, stderr)
	}
	if exit, _, stderr := w.run("beta", "manifest", "update"); strings.Contains(stderr, "RUNOS_EXPECT_ENV") {
		t.Errorf("refused after the set-up: exit %d, stderr %q", exit, stderr)
	}
}

// A key from the shell is enough to call the API of the default environment, also without a config file.
func TestExpectedEnvWithoutAConfigurationSendsNoKey(t *testing.T) {
	w := newExpectEnvWorld(t)
	t.Setenv("RUNOS_API_KEY", "synthetic-key")
	for line, exitWant := range map[string]int{
		"version --json": 1, "config env --nope": 1, "config env beta --nope": 1, "config get --nope": 1,
		"config set cid abc123": 1, "config set": 1, "manifest update": 1,
	} {
		t.Run(line, func(t *testing.T) {
			w.t = t
			exit, _, stderr := w.run("beta", strings.Fields(line)...)
			if exit != exitWant || stderr == "" {
				t.Errorf("exit %d, stderr %q", exit, stderr)
			}
			if n, files := w.hits.Swap(0), w.files(); n != 0 || files != "" {
				t.Errorf("%d requests, files %q", n, files)
			}
		})
	}
}

// Without the variable, and with the right one, a command reaches the API as before.
func TestExpectedEnvChangesNothingElse(t *testing.T) {
	for _, expect := range []string{"", "prod"} {
		t.Run("expect "+expect, func(t *testing.T) {
			w := newExpectEnvWorld(t)
			w.configure("prod")
			_, _, stderr := w.run(expect, "manifest", "update")
			if w.hits.Load() == 0 || strings.Contains(stderr, "RUNOS_EXPECT_ENV") {
				t.Errorf("%d requests, stderr %q", w.hits.Load(), stderr)
			}
		})
	}
}
