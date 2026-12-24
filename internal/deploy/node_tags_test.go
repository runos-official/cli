package deploy

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// An explicit empty list must reach the server and stay in the file: it means
// "no tags", and no line may come to mean "keep them" (FCR 4107).
func TestNodeTagsKeepAnEmptyListApartFromNoLine(t *testing.T) {
	for _, tc := range []struct{ name, line, wire, file string }{
		{"no line", "", "", ""},
		{"no value", "nodeAffinityTags:\n", "", ""},
		{"empty", "nodeAffinityTags: []\n", `"nodeAffinityTags":[]`, "nodeAffinityTags: []"},
		{"one", "nodeAffinityTags: [gpu]\n", `"nodeAffinityTags":["gpu"]`, "- gpu"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "runos.yaml")
			if err := os.WriteFile(path, []byte("app: demo\nport: 3000\n"+tc.line), 0o600); err != nil {
				t.Fatal(err)
			}
			c, err := LoadConfig(path)
			if err != nil {
				t.Fatal(err)
			}
			wire, err := json.Marshal(c)
			if err != nil {
				t.Fatal(err)
			}
			if err := SaveConfig(path, c); err != nil {
				t.Fatal(err)
			}
			file, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			for got, want := range map[string]string{string(wire): tc.wire, string(file): tc.file} {
				if !strings.Contains(got, want) || want == "" && strings.Contains(got, "nodeAffinityTags") {
					t.Errorf("got %s\nwant %q", got, want)
				}
			}
		})
	}
}

// The names are compared as the server does: key and value, without the spaces
// around them, and a bare key is another tag than the same key with a value.
func TestNodeTagsThatGo(t *testing.T) {
	c := &DeployConfig{NodeAffinityTags: TagList{" gpu ", "disk: ssd", "zone:a:b"}}
	got := c.NodeTagsThatGo([]string{"gpu", "gpu:a100", "disk:ssd", "disk", "zone:a:b", "GPU"})
	if want := []string{"gpu:a100", "disk", "GPU"}; !slices.Equal(got, want) {
		t.Errorf("gone = %q, want %q", got, want)
	}
}
