package cmd

import (
	"github.com/spf13/cobra"
)

// addRetiredScopedFlag keeps --scoped accepted on runos deploy, runos
// follow and runos jobs follow, hidden from help. Story 491 retired the
// mode it selected: the target selects the preparation route and the
// job selects the follow route. No code reads the flag or RUNOS_SCOPED,
// so scripts that still pass either keep working and change nothing.
func addRetiredScopedFlag(cmd *cobra.Command) {
	cmd.Flags().Bool("scoped", false, "retired; accepted and ignored")
	_ = cmd.Flags().MarkHidden("scoped")
}
