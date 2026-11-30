package cmd

import (
	"os"
	"strings"
	"testing"
)

/*
FCR 1577. RUNOS_API_URL bypassed every check, so `RUNOS_API_URL=http://<host> runos <command>` sent
the account credential in clear on every call. The root hook refuses the selected API URL before
any command, or the config bootstrap, reaches the network.
*/
func TestRootRefusesACleartextAPIURLBeforeAnyCall(t *testing.T) {
	ct := noNetwork(t)
	for _, tc := range []struct {
		name, env, stored string
		wantSource        string
	}{
		{name: "env override", env: "http://api.example.com", stored: "https://api.example.com", wantSource: "RUNOS_API_URL"},
		{name: "stored value", stored: "http://api.example.com", wantSource: "api-url"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writeConfig(t, tc.stored, "aaaaa", false)
			// writeConfig sets RUNOS_API_KEY empty, which the hook refuses first. t.Setenv restores it.
			os.Unsetenv("RUNOS_API_KEY")
			t.Setenv("RUNOS_API_URL", tc.env)
			c, _, err := rootCmd.Find([]string{"status"})
			if err != nil {
				t.Fatal(err)
			}
			err = rootCmd.PersistentPreRunE(c, nil)
			if err == nil {
				t.Fatal("a plain http API URL on a remote host must be refused")
			}
			if !strings.Contains(err.Error(), tc.wantSource) || !strings.Contains(err.Error(), "https") {
				t.Errorf("refusal must name the source %q and the fix, got %q", tc.wantSource, err)
			}
		})
	}
	if n := ct.calls.Load(); n != 0 {
		t.Errorf("the refusal must come before any network call, got %d", n)
	}
}

// A local development conductor on this machine keeps working over plain http.
func TestRootAcceptsAPlainHTTPAPIURLOnLoopback(t *testing.T) {
	noNetwork(t)
	writeConfig(t, "http://127.0.0.1:1", "aaaaa", false)
	os.Unsetenv("RUNOS_API_KEY")
	t.Setenv("RUNOS_API_URL", "http://localhost:1")
	c, _, err := rootCmd.Find([]string{"status"})
	if err != nil {
		t.Fatal(err)
	}
	if err := rootCmd.PersistentPreRunE(c, nil); err != nil && strings.Contains(err.Error(), "https") {
		t.Errorf("a loopback API URL must not be refused, got %v", err)
	}
}
