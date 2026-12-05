package dynacmd

import (
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// redactedFlagNamePattern matches (case-insensitively) a flag or field
// name that carries a secret rather than a target: values, queries,
// passwords, secrets, tokens, credentials, and a compound ending in
// "key" (`api-key`, `sshKey`, `private-key`). A bare `key` is exempt: in
// every manifest it is a name (a Valkey key, a build-arg or config key,
// a tag key, a backup object key), which is exactly the kind of target
// the prompt exists to show. `keyspace` does not end in key and stays
// visible.
var redactedFlagNamePattern = regexp.MustCompile(`(?i)(value|query|password|secret|token|.key$|apikey|credential)`)

const redactedMarker = "<redacted>"

// redactedFlagName reports whether the target line must print
// `<redacted>` in place of the value of this name.
func redactedFlagName(name string) bool {
	return redactedFlagNamePattern.MatchString(name)
}

// redactedInput applies redactedFlagName to both spellings of an input: the field name
// (`apiKey`) and the flag (`api-key`).
func redactedInput(name string) bool {
	return redactedFlagName(name) || redactedFlagName(flagNameFor(name))
}

// inputValueText renders the value of one input for the target line. A secret shaped name
// redacts its whole value, at any depth. A map prints as `{k=v, ...}` and a list prints
// comma joined.
func inputValueText(name string, value any) string {
	if redactedInput(name) {
		return redactedMarker
	}
	return valueText(value)
}

func valueText(value any) string {
	if value == nil {
		return "null"
	}
	v := reflect.ValueOf(value)
	switch v.Kind() {
	case reflect.Map:
		entries := make([]string, 0, v.Len())
		for it := v.MapRange(); it.Next(); {
			key := fmt.Sprint(it.Key().Interface())
			entries = append(entries, printableValue(key)+"="+inputValueText(key, it.Value().Interface()))
		}
		slices.Sort(entries)
		return "{" + strings.Join(entries, ", ") + "}"
	case reflect.Slice, reflect.Array:
		if v.Len() == 0 {
			return "[]"
		}
		items := make([]string, v.Len())
		for i := range items {
			items[i] = valueText(v.Index(i).Interface())
		}
		return strings.Join(items, ",")
	}
	return printableValue(fmt.Sprint(value))
}

// printableValue returns s, or its Go quoted form when s is empty or holds a space or a
// character that does not print. A value from a body file then cannot add a line, move the
// cursor, or read as a further entry of the target line.
func printableValue(s string) string {
	unsafe := func(r rune) bool { return unicode.IsSpace(r) || !unicode.IsPrint(r) }
	if s == "" || !utf8.ValidString(s) || strings.ContainsFunc(s, unsafe) {
		return strconv.Quote(s)
	}
	return s
}

// isDefaultValue reports whether value is the manifest default. The two sides can differ in
// Go type (a JSON default is a float64, a flag value an int), so the JSON forms compare. An
// input with no default has no value that equals it.
func isDefaultValue(value, def any) bool {
	if def == nil {
		return false
	}
	a, aErr := json.Marshal(value)
	b, bErr := json.Marshal(def)
	return aErr == nil && bErr == nil && string(a) == string(b)
}
