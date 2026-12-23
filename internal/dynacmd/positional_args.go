package dynacmd

import (
	"fmt"
	"strings"

	"github.com/runos-official/cli/internal/manifest"
	"github.com/spf13/cobra"
)

/*
positionalArgs allows as many arguments as the command has positional fields. It also catches
`--vm-host false`: a boolean flag reads a value only behind "=", so that form sets the flag to TRUE
and leaves "false" as an argument, for example as the node id (FCR 220).

"true" or "false" can be a real argument, so it is refused only where it cannot be one: when there
are too many arguments, or next to a flag of a required boolean, which always needs a value.
*/
func positionalArgs(cmdDef manifest.Command) cobra.PositionalArgs {
	atMost := cobra.MaximumNArgs(countPositionalFields(cmdDef) + len(conveniencePositionalFields(cmdDef)))
	return func(c *cobra.Command, args []string) error {
		err := atMost(c, args)
		if flags, value := looseBooleanValue(c, cmdDef, args, err != nil); len(flags) == 1 {
			return fmt.Errorf("--%s takes its value behind an equals sign: write it as --%s=%s", flags[0], flags[0], value)
		} else if len(flags) > 1 {
			return fmt.Errorf("a flag takes true or false behind an equals sign: write it as --<flag>=%s (one of --%s)", value, strings.Join(flags, ", --"))
		}
		return err
	}
}

// looseBooleanValue returns an argument "true" or "false" and the boolean flags on the line that it
// can belong to. The order of flags and arguments is not known here, so it does not guess one.
func looseBooleanValue(c *cobra.Command, cmdDef manifest.Command, args []string, tooMany bool) (flags []string, value string) {
	for _, arg := range args {
		if arg == "true" || arg == "false" {
			value = arg
		}
	}
	if value == "" || cmdDef.Input == nil {
		return nil, ""
	}
	for _, field := range cmdDef.Input.Fields {
		name := flagNameFor(field.Name)
		if field.Type == "boolean" && (tooMany || field.Required) && c.Flags().Changed(name) {
			flags = append(flags, name)
		}
	}
	return flags, value
}
