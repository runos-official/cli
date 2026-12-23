package cmd

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// FCR 231: a gated command that takes an id (`runos vms show <id> --cid x`) lost the module hint,
// because the id became a part of the path that the full command list was asked for.
func TestAGatedCommandWithAnIDNamesTheEnableCommand(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want bool
	}{
		{[]string{"vms", "show", "vm1"}, true},
		{[]string{"vms", "show", "vm1", "--cid", "abc"}, true},
		{[]string{"vms", "nope", "vm1"}, false},
		{[]string{"vms", "nope", "show"}, false},
	} {
		fake := newModuleConductor(t, moduleConductorOpts{bareHasVMs: true})
		var explained bool
		out := captureStderr(t, func() { explained = explainUnresolvedParentSurvivor(survivorTree(), tc.args) })
		fake.Close()
		if explained != tc.want || strings.Contains(out, "runos account modules enable virt") != tc.want {
			t.Errorf("%v: explained %v, want %v:\n%s", tc.args, explained, tc.want, out)
		}
		if tc.want && !strings.Contains(out, "`vms show` is a real RunOS command") {
			t.Errorf("%v: the hint names another command:\n%s", tc.args, out)
		}
	}
}

func TestAFlagBehindTheIDOfAGatedCommandKeepsTheHint(t *testing.T) {
	fake := newModuleConductor(t, moduleConductorOpts{bareHasVirtShape: true})
	defer fake.Close()
	if existing, _, err := rootCmd.Find([]string{"nodes"}); err == nil && existing != rootCmd {
		rootCmd.RemoveCommand(existing)
		defer rootCmd.AddCommand(existing)
	}
	nodes := &cobra.Command{Use: "nodes"}
	nodes.AddCommand(&cobra.Command{Use: "cordon", Run: func(*cobra.Command, []string) {}})
	strictenParentExitCodes(nodes)
	rootCmd.AddCommand(nodes)
	defer rootCmd.RemoveCommand(nodes)
	previous := os.Args
	os.Args = []string{"runos", "nodes", "virt-shape", "n1abc", "--cid", "abc"}
	defer func() { os.Args = previous }()

	out := captureStderr(t, func() { explainPossiblyStaleManifest(errors.New("unknown flag: --cid")) })
	if !strings.Contains(out, "runos account modules enable virt") || strings.Contains(out, "this flag really does not exist") {
		t.Errorf("stderr:\n%s", out)
	}
}
