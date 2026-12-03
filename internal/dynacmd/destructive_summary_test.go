package dynacmd

import (
	"github.com/runos-official/cli/internal/manifest"
	"github.com/spf13/cobra"
)

// destructiveSummary is the target line of one call, for the tests that assert the line only.
func destructiveSummary(c *cobra.Command, cmdDef manifest.Command, args []string) string {
	call, err := describeDestructiveCall(c, cmdDef, args)
	if err != nil {
		return "error: " + err.Error()
	}
	return call.target
}
