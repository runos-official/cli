package dynacmd

import (
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/manifest"
	"github.com/spf13/cobra"
)

func builtTree(commands ...manifest.Command) *cobra.Command {
	m := &manifest.Manifest{Commands: commands}
	root := &cobra.Command{Use: "runos", SilenceErrors: true, SilenceUsage: true}
	root.AddCommand(NewBuilder(m, NewExecutor("http://127.0.0.1:0")).BuildCommands()...)
	return root
}

// FCR 3181: the runnable commands do not depend on the order of the manifest.
func TestAParentCommandIsRunnableInEveryManifestOrder(t *testing.T) {
	list := manifest.Command{Command: "integrations/backup-files", Method: "GET", Endpoint: "/:aid/files"}
	remove := manifest.Command{Command: "integrations/backup-files/delete", Method: "GET", Endpoint: "/:aid/files/delete"}
	for name, order := range map[string][]manifest.Command{"parent first": {list, remove}, "child first": {remove, list}} {
		t.Run(name, func(t *testing.T) {
			root := builtTree(order...)
			for _, path := range [][]string{{"integrations", "backup-files"}, {"integrations", "backup-files", "delete"}} {
				found, rest, err := root.Find(path)
				if err != nil || len(rest) != 0 || !found.Runnable() {
					t.Errorf("%v is not runnable (rest %v, err %v)", path, rest, err)
				}
			}
		})
	}
}

// FCR 3159: a field that collides with a flag of the CLI breaks its own command only.
func TestACollidingManifestFieldBreaksOnlyItsCommand(t *testing.T) {
	for _, name := range []string{"file", "json", "yes", "follow", "cid"} {
		t.Run(name, func(t *testing.T) {
			root := builtTree(
				manifest.Command{
					Command: "things/remove", Method: "DELETE", Endpoint: "/:aid/:cid/things",
					Input:  &manifest.Input{Fields: []manifest.Field{{Name: name, Type: "string"}}},
					Output: &manifest.Output{Fields: []manifest.OutputField{{Name: "jobId"}}},
				},
				manifest.Command{Command: "things/list", Method: "GET", Endpoint: "/:aid/things"},
			)
			if found, rest, err := root.Find([]string{"things", "list"}); err != nil || len(rest) != 0 || !found.Runnable() {
				t.Errorf("the other command is gone: %v", err)
			}
			root.SetArgs([]string{"things", "remove", "--" + name, "x", "-y"})
			err := root.Execute()
			if err == nil || !strings.Contains(err.Error(), "redefined: "+name) {
				t.Errorf("error = %v, want it to name the collision", err)
			}
		})
	}
}
