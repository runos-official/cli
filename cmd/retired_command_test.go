package cmd

import (
	"errors"
	"os"
	"strings"
	"testing"
)

// FCR 3828: a removed command names its replacement, on both shapes of the cobra error.
func TestARetiredCommandNamesItsReplacement(t *testing.T) {
	cases := []struct {
		name string
		args []string
		err  string
	}{
		{"argument", []string{"runos", "clusters", "kubeconfig", "abc12"}, `unknown command "kubeconfig" for "runos clusters"`},
		{"flag first", []string{"runos", "clusters", "kubeconfig", "--cid", "abc12"}, "unknown flag: --cid"},
		{"argument and flag", []string{"runos", "clusters", "kubeconfig", "abc12", "--json"}, "unknown flag: --json"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fake := newModuleConductor(t, moduleConductorOpts{})
			defer fake.Close()
			oldArgs := os.Args
			os.Args = c.args
			defer func() { os.Args = oldArgs }()

			out := captureStderr(t, func() { explainPossiblyStaleManifest(errors.New(c.err)) })

			if !strings.Contains(out, "`runos clusters kubeconfig` was removed. Use `runos kube access` instead.") {
				t.Errorf("stderr does not name the replacement:\n%s", out)
			}
			if strings.Contains(out, "really does not exist") {
				t.Errorf("a retired command was called unknown:\n%s", out)
			}
		})
	}
}

func TestRetiredCommandNoticeMatchesWholeWords(t *testing.T) {
	for _, path := range []string{"", "clusters", "clusters/kubeconfigs", "clusters/list"} {
		if got := retiredCommandNotice(path); got != "" {
			t.Errorf("path %q: unexpected notice %q", path, got)
		}
	}
}

// Every replacement must be a command that this CLI has.
func TestRetiredCommandReplacementsExist(t *testing.T) {
	for path, replacement := range retiredCommands {
		words := strings.Fields(replacement)[1:]
		found, rest, err := rootCmd.Find(words)
		if err != nil || len(rest) != 0 || found == rootCmd {
			t.Errorf("%s: replacement %q does not resolve", path, replacement)
		}
	}
}
