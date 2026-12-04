package dynacmd

import (
	"encoding/json"
	"testing"
	"time"
)

func TestClusterIDFault(t *testing.T) {
	tests := []struct {
		name  string
		value any
		want  string
	}{
		{"an id", "abc123", ""},
		// The shape is a second question (ValidateClusterIDShape).
		{"text that is no id", "abc def", ""},
		{"null", nil, "null"},
		{"empty", "", "an empty string"},
		{"blanks", " \t\n", "an empty string"},
		{"a JSON number", float64(7), "a number"},
		{"a YAML number", 7, "a number"},
		{"a preserved number", json.Number("7"), "a number"},
		{"a boolean", false, "a boolean"},
		{"a list", []any{"abc123"}, "a list"},
		{"a map", map[string]any{"id": "abc123"}, "a map"},
		{"another type", time.Time{}, "not a string"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ClusterIDFault(tt.value); got != tt.want {
				t.Errorf("ClusterIDFault(%#v) = %q, want %q", tt.value, got, tt.want)
			}
		})
	}
}

// The body file sentences of the command line stay as they were before the shared judgement.
func TestSelectorFaultKeepsItsSentences(t *testing.T) {
	quote := "not a string (quote it, because YAML can rewrite an unquoted id)"
	tests := []struct {
		field string
		value any
		want  string
	}{
		{"cid", "abc123", ""},
		{"cid", nil, "null"},
		{"cid", "  ", "an empty string"},
		{"cid", 7, quote},
		{"cid", true, quote},
		{"cid", time.Time{}, quote},
		{"cid", []any{}, "a list"},
		{"cid", map[string]any{}, "a map"},
		{"id", 7, ""},
		{"id", true, ""},
		{"id", time.Time{}, ""},
		{"id", nil, "null"},
		{"id", "", "an empty string"},
		{"id", []any{}, "a list"},
		{"id", map[string]any{}, "a map"},
	}
	for _, tt := range tests {
		if got := selectorFault(tt.field, tt.value); got != tt.want {
			t.Errorf("selectorFault(%q, %#v) = %q, want %q", tt.field, tt.value, got, tt.want)
		}
	}
}
