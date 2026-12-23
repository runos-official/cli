package dynacmd

import (
	"io"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/manifest"
	"github.com/spf13/cobra"
)

// FCR 220: `configure-virt-shape --vm-host false` sets the flag to TRUE and takes "false" as the
// node id, because a boolean flag reads a value only behind "=".
func TestABooleanValueWithoutTheEqualsSignIsRefused(t *testing.T) {
	def := manifest.Command{
		Command: "nodes/configure-virt-shape", Method: "POST", Endpoint: "/:aid/nodes/:nid/virt-shape",
		Input: &manifest.Input{Fields: []manifest.Field{
			{Name: "nid", Type: "string", Required: true, Positional: true},
			{Name: "vmHost", Type: "boolean", Required: true},
			{Name: "force", Type: "boolean"},
		}},
	}
	const hint = "write it as "
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--vm-host", "false"}, hint + "--vm-host=false"},
		{[]string{"n1abc", "--vm-host", "true"}, hint + "--vm-host=true"},
		{[]string{"n1abc", "--vm-host=true", "--force", "false"}, hint + "--<flag>=false (one of --vm-host, --force)"},
		{[]string{"n1abc", "extra", "--vm-host=true"}, "accepts at most 1 arg(s), received 2"},
		{[]string{"n1abc", "--vm-host=false"}, ""},
		{[]string{"true"}, ""},
	} {
		c := (&Builder{}).buildLeafCommand("configure-virt-shape", def)
		c.RunE = func(*cobra.Command, []string) error { return nil }
		c.SetArgs(tc.args)
		c.SetOut(io.Discard)
		c.SetErr(io.Discard)
		err := c.Execute()
		if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
			t.Errorf("%v: err = %v, want %q", tc.args, err, tc.want)
		}
	}
}
