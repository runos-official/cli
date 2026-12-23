package dynacmd

import (
	"fmt"
	"slices"
	"strings"

	"github.com/runos-official/cli/internal/manifest"
	"github.com/spf13/cobra"
)

// treePath returns the command words of a manifest path, without its
// placeholder segments such as {id}: those are metadata, and their values
// come from input fields.
func treePath(command string) []string {
	return slices.DeleteFunc(strings.Split(displayPathFor(command), "/"), placeholderRegex.MatchString)
}

// parentsFirst orders commands so that a command comes before the commands
// under it. The tree builder makes an empty group for a parent it has not
// seen, and then skips the parent's own command, so a manifest that names
// the child first lost the parent (FCR 3181). The sort is stable: of two
// entries with one path, the first still wins.
func parentsFirst(commands []manifest.Command) {
	slices.SortStableFunc(commands, func(a, b manifest.Command) int {
		return len(treePath(a.Command)) - len(treePath(b.Command))
	})
}

// buildLeafSafely is buildLeafCommand for a definition that may not fit
// this CLI. A field with the name of one of the CLI's own flags makes the
// flag package panic, and every command is built at startup, so one such
// field stopped every command of the CLI (FCR 3159). Only the command that
// the definition describes fails now.
func (b *Builder) buildLeafSafely(name string, cmdDef manifest.Command) (cmd *cobra.Command) {
	defer func() {
		if fault := recover(); fault != nil {
			cmd = unusableCommand(name, cmdDef, fault)
		}
	}()
	return b.buildLeafCommand(name, cmdDef)
}

// unusableCommand stands in for a command that could not be built. It sends
// nothing: whatever its arguments are, it fails and names the fault.
func unusableCommand(name string, cmdDef manifest.Command, fault any) *cobra.Command {
	return &cobra.Command{
		Use:                name,
		Short:              firstSentence(cmdDef.Description),
		DisableFlagParsing: true,
		SilenceUsage:       true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return fmt.Errorf("this CLI cannot run %q, because the server's definition of the command does not fit it (%v). Run 'runos update', and report the problem if it stays", cmd.CommandPath(), fault)
		},
	}
}
