package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// FCR 3288: `config set` and `config get` echo an address, and it can hold a credential.
func TestConfigTextsPrintNoUserInformation(t *testing.T) {
	const secret = "s3cr3t-marker"
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	if err := os.MkdirAll(filepath.Join(home, ".runos"), 0o700); err != nil {
		t.Fatal(err)
	}
	saved := `{"account_id":"acc-1","console_url":"https://console.example.test","conductor_url":"https://api.example.test"}`
	if err := os.WriteFile(filepath.Join(home, ".runos", "config.json"), []byte(saved), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{
		"https://user:" + secret + "@api.example.test",
		"https://" + secret + "@api.example.test",
		"user:" + secret + "@api.example.test",
		"https://user:" + secret + "%zz@api.example.test",
	} {
		t.Setenv("RUNOS_API_URL", value)
		t.Setenv("CONSOLE_URL", value)
		for _, args := range [][]string{nil, {"api-url"}, {"console-url"}} {
			var err error
			out := captureStdout(t, func() { err = runConfigGet(&cobra.Command{}, args) })
			if err != nil || strings.TrimSpace(out) == "" || strings.Contains(out, secret) {
				t.Errorf("config get %v: err %v, prints:\n%s", args, err, out)
			}
		}
		if err := validateConfigSet("console-url", value); err != nil && strings.Contains(err.Error(), secret) {
			t.Errorf("config set prints the credential: %v", err)
		}
	}
}
