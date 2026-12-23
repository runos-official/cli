package dynacmd

import (
	"fmt"
	"strings"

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
			return secretAsID(field.Name)
		}
	}
	return nil
}

// RefuseSecretInToolCall is the same rule for a tool call: no argument that the request path or a
// positional field takes may hold a RunOS secret. A model can write the id with the entity in front
// of it ("app_id" for "id"), so such a name counts too, unless it is a field of its own.
func RefuseSecretInToolCall(cmdDef manifest.Command, args map[string]any) error {
	if cmdDef.Input == nil {
		return nil
	}
	declared := map[string]bool{}
	for _, field := range cmdDef.Input.Fields {
		declared[field.Name] = true
	}
	for _, field := range cmdDef.Input.Fields {
		if !field.Positional && !selectsTarget(cmdDef, field.Name) {
			continue
		}
		for name, value := range args {
			names := name == field.Name || (!declared[name] && strings.HasSuffix(name, "_"+field.Name))
			if names && runosSecretPattern.MatchString(QueryParamValue(value)) {
				return secretAsID(name)
			}
		}
	}
	return nil
}

// RefuseSecretAsID refuses a RunOS secret in the argument name, which takes an id.
func RefuseSecretAsID(name string, value any) error {
	if runosSecretPattern.MatchString(QueryParamValue(value)) {
		return secretAsID(name)
	}
	return nil
}

func secretAsID(name string) error {
	return fmt.Errorf("the value of %q has the shape of a RunOS secret, so it is not shown here and nothing was sent. Pass the public id, not the secret", name)
}
