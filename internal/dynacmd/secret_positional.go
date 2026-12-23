package dynacmd

import (
	"fmt"

	"github.com/runos-official/cli/internal/manifest"
)

// refuseSecretPositional refuses a call whose positional field, given as an argument, a flag or
// in the -f file, holds a RunOS secret (FCR 3173). A positional is an id or a name in the
// request path, so a secret there is a wrong paste: printed it lands on the screen, and sent it
// lands in the access logs. The refusal names the field and never the value.
func refuseSecretPositional(args []string, cmdDef manifest.Command, input map[string]any) error {
	if cmdDef.Input == nil {
		return nil
	}
	slot := -1
	for _, field := range cmdDef.Input.Fields {
		if !field.Positional {
			continue
		}
		slot++
		argument := slot < len(args) && runosSecretPattern.MatchString(args[slot])
		value, given := input[field.Name]
		if argument || (given && runosSecretPattern.MatchString(QueryParamValue(value))) {
			return fmt.Errorf("the value of %q has the shape of a RunOS secret, so it is not shown here and nothing was sent. Pass the public id, not the secret", field.Name)
		}
	}
	return nil
}
