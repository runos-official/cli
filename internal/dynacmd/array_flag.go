package dynacmd

import (
	"fmt"
	"strings"

	"github.com/runos-official/cli/internal/manifest"
)

// arrayFlagUsage is appended to the help of a flag that takes a list of
// objects, so that the help shows a value that works. A list of plain
// values needs no hint: the flag is repeated once per value.
func arrayFlagUsage(flagName string, field manifest.Field) string {
	if field.ItemType != "object" || field.Format == "key_value" {
		return ""
	}
	return fmt.Sprintf(" (a list of objects: repeat the flag with one JSON object each, such as --%s '%s', or pass one JSON list; '[]' is the empty list)", flagName, listItemExample(field))
}

// listItemExample is one object of the list, with the fields that it must
// have, or with all of them when the manifest marks none as required.
func listItemExample(field manifest.Field) string {
	if len(field.ItemFields) == 0 {
		return "{...}"
	}
	var required, all []string
	for _, f := range field.ItemFields {
		pair := fmt.Sprintf("%q:%s", f.Name, exampleValue(f))
		all = append(all, pair)
		if f.Required {
			required = append(required, pair)
		}
	}
	if len(required) == 0 {
		required = all
	}
	return "{" + strings.Join(required, ",") + "}"
}

func exampleValue(f manifest.Field) string {
	switch f.Type {
	case "integer", "number":
		return "1"
	case "boolean":
		return "true"
	case "array":
		if f.ItemType == "object" {
			return "[{...}]"
		}
		return `["..."]`
	case "object":
		return "{...}"
	}
	return `"..."`
}
