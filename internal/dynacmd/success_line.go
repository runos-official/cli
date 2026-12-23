package dynacmd

import (
	"strings"

	"github.com/runos-official/cli/internal/manifest"
	"github.com/spf13/cobra"
)

// successLine says what a change without an answer body did: the command and the ids that the
// caller gave it. Such a change printed one empty line only (FCR 3304). The line goes to stderr,
// because scripts read stdout. A value that has the shape of a RunOS secret is not repeated.
func successLine(cmd *cobra.Command, args []string, cmdDef manifest.Command) string {
	line := strings.TrimPrefix(cmd.CommandPath(), cmd.Root().Name()+" ") + " succeeded"
	if cmdDef.Input == nil {
		return line
	}
	var ids []string
	slot := -1
	for _, field := range cmdDef.Input.Fields {
		if !field.Positional {
			continue
		}
		if slot++; slot < len(args) && args[slot] != "" && !runosSecretPattern.MatchString(args[slot]) {
			ids = append(ids, field.Name+"="+printableValue(args[slot]))
		}
	}
	if len(ids) == 0 {
		return line
	}
	return line + ": " + strings.Join(ids, " ")
}
