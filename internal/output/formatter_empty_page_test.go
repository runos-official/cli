package output

import (
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/manifest"
)

// FCR 3160: "No items found" for a page that has a next one reads as an empty list.
func TestAnEmptyPageIsNotAnEmptyList(t *testing.T) {
	const none, more = "No items found", "This page holds no items. More pages exist."
	definition := &manifest.Output{Type: "array", Fields: []manifest.OutputField{{Name: "id"}, {Name: "name"}}}
	for data, want := range map[string]string{
		`{"files":[],"nextCursor":"PAGE2"}`: more,
		`{"files":[],"nextCursor":""}`:      none,
		`{"files":[],"nextCursor":null}`:    none,
		`{"files":[]}`:                      none,
		`[]`:                                none,
	} {
		out := captureStdout(t, func() {
			if err := NewFormatter(false).Format([]byte(data), definition); err != nil {
				t.Fatal(err)
			}
		})
		if strings.TrimSpace(out) != want {
			t.Errorf("%s printed %q, want %q", data, out, want)
		}
	}
}
