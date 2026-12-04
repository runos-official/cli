package dynacmd

import (
	"encoding/json"
	"reflect"
	"strings"
)

// The faults of a cid value that is not one string. selectorFault compares against them.
const (
	faultNumber    = "a number"
	faultBoolean   = "a boolean"
	faultNotString = "not a string"
)

// ClusterIDFault says why value names no cluster, or "" for a string that holds a non-blank
// character. The command line and the MCP server both call it, so a value that one refuses
// never reads as "no value" on the other. The shape of the id is ValidateClusterIDShape.
// The phrase never holds the value.
func ClusterIDFault(value any) string {
	switch v := value.(type) {
	case nil:
		return "null"
	case string:
		if strings.TrimSpace(v) == "" {
			return "an empty string"
		}
		return ""
	case json.Number:
		return faultNumber
	}
	switch reflect.ValueOf(value).Kind() {
	case reflect.Slice, reflect.Array:
		return "a list"
	case reflect.Map:
		return "a map"
	case reflect.Bool:
		return faultBoolean
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		return faultNumber
	}
	return faultNotString
}
