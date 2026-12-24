package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// FCR 1624: `config get` printed the saved values and never said that a variable of this shell
// overrides them, so it disagreed with `whoami` about the account in use.
func TestConfigGetNamesTheVariablesThatOverrideTheFile(t *testing.T) {
	const secret = "s3cr3t-marker"
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for _, name := range []string{"RUNOS_ACCOUNT_ID", "RUNOS_CLUSTER_ID", "RUNOS_API_KEY", "RUNOS_API_URL", "CONSOLE_URL"} {
		t.Setenv(name, "")
	}
	if err := os.MkdirAll(filepath.Join(home, ".runos"), 0o700); err != nil {
		t.Fatal(err)
	}
	saved := `{"account_id":"acc-1","default_cluster_id":"cl1","console_url":"https://console.example.test","conductor_url":"https://api.example.test"}`
	if err := os.WriteFile(filepath.Join(home, ".runos", "config.json"), []byte(saved), 0o600); err != nil {
		t.Fatal(err)
	}
	get := func(args ...string) (stdout, stderr string) {
		t.Helper()
		var err error
		stderr = captureStderr(t, func() {
			stdout = captureStdout(t, func() { err = runConfigGet(&cobra.Command{}, args) })
		})
		if err != nil {
			t.Fatal(err)
		}
		return stdout, stderr
	}

	if _, notes := get(); notes != "" {
		t.Errorf("without a variable nothing overrides, but it prints %q", notes)
	}

	t.Setenv("RUNOS_ACCOUNT_ID", "acc-2")
	t.Setenv("RUNOS_API_KEY", secret)
	t.Setenv("RUNOS_API_URL", "https://user:"+secret+"@api.two.example.test")
	out, notes := get()
	if !strings.Contains(out, "acc-1") {
		t.Errorf("the saved account is gone from the output:\n%s", out)
	}
	for _, want := range []string{"RUNOS_ACCOUNT_ID", "acc-2", "RUNOS_API_KEY", "RUNOS_API_URL"} {
		if !strings.Contains(notes, want) {
			t.Errorf("the notes lack %q:\n%s", want, notes)
		}
	}
	if strings.Contains(out+notes, secret) {
		t.Errorf("a secret is printed:\n%s%s", out, notes)
	}
	if strings.Contains(notes, "CONSOLE_URL") || strings.Contains(notes, "RUNOS_CLUSTER_ID") {
		t.Errorf("a variable that is not set is named:\n%s", notes)
	}

	if out, notes := get("account-id"); strings.TrimSpace(out) != "acc-1" || !strings.Contains(notes, "acc-2") || strings.Contains(notes, "RUNOS_API_URL") {
		t.Errorf("one key: out %q, notes %q", out, notes)
	}
	configGetJSON = true
	t.Cleanup(func() { configGetJSON = false })
	out, _ = get()
	var doc map[string]string
	if err := json.Unmarshal([]byte(out), &doc); err != nil || doc["account-id"] != "acc-1" {
		t.Errorf("--json changed: %v, %s", err, out)
	}
}
