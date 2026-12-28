package cmd

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

// Cursor starts the guard before every MCP call. With a configuration that holds a credential and an
// old command list, the start of any other command asks the API for a new list. The guard decides from
// its input alone, so it must send no request and change no file.
func TestCursorGuard_LoadsNoCommandList(t *testing.T) {
	binary := cursorGuardBinary(t)
	var hits atomic.Int32
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"version":"2.0.0","commands":[]}`))
	}))
	t.Cleanup(api.Close)

	home := t.TempDir()
	dir := filepath.Join(home, ".runos")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		"config.json":      `{"account_id":"acct1","api_key":"synthetic-key","conductor_url":"` + api.URL + `"}`,
		manifestFileName:   `{"version":"1.0.0","commands":[]}`,
		"manifest.account": "acct1",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	before := filesUnder(t, home)

	start := func(args ...string) string {
		command := exec.Command(binary, args...)
		command.Env = cursorGuardEnv(home)
		command.Stdin = strings.NewReader(`{"mcp_server_name":"runos-write","tool_input":{}}`)
		out, _ := command.Output()
		return string(out)
	}
	if out := start("mcp", "cursor-guard"); !strings.Contains(out, `"ask"`) {
		t.Errorf("the guard gave no decision: %q", out)
	}
	if got := hits.Load(); got != 0 {
		t.Errorf("the guard sent %d requests, want none", got)
	}
	if after := filesUnder(t, home); after != before {
		t.Errorf("the guard changed the files of the home folder\n--- before ---\n%s\n--- after ---\n%s", before, after)
	}

	// The same home makes another command ask, so the check above can fail.
	start("version")
	if hits.Load() == 0 {
		t.Error("no command asks the API with this home, so the test proves nothing")
	}
}

// filesUnder returns the path and the content of every file under dir.
func filesUnder(t *testing.T, dir string) string {
	t.Helper()
	var all strings.Builder
	err := filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		all.WriteString(path + "\n" + string(data) + "\n")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return all.String()
}

// cursorGuardEnv is the environment of the caller with this home folder and without any RunOS variable.
func cursorGuardEnv(home string, more ...string) []string {
	env := []string{"HOME=" + home, "USERPROFILE=" + home}
	for _, entry := range os.Environ() {
		if name, _, _ := strings.Cut(entry, "="); name != "HOME" && name != "USERPROFILE" && !strings.HasPrefix(name, "RUNOS_") {
			env = append(env, entry)
		}
	}
	return append(env, more...)
}
