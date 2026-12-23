package dynacmd

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/runos-official/cli/internal/manifest"
	"github.com/spf13/cobra"
)

// FCR 549: a `nodeAffinityTags:` line without a value went out as null, which the API refuses.
func TestAnEmptyAffinityLineIsLeftOutOfACreate(t *testing.T) {
	affinity := manifest.Field{Name: "nodeAffinityTags", Type: "array"}
	required := affinity
	required.Required = true
	for _, row := range []struct {
		name, command, line string
		field               manifest.Field
		want                any
		sent                bool
	}{
		{"no value", "services/valkey/add", "nodeAffinityTags:", affinity, nil, false},
		{"null", "services/valkey/add", "nodeAffinityTags: null", affinity, nil, false},
		{"an empty list", "services/valkey/add", "nodeAffinityTags: []", affinity, []any{}, true},
		{"a list", "services/valkey/add", "nodeAffinityTags: [gpu]", affinity, []any{"gpu"}, true},
		{"a wrong value", "services/valkey/add", "nodeAffinityTags: gpu", affinity, "gpu", true},
		{"an update", "services/valkey/{id}/update", "nodeAffinityTags:", affinity, nil, true},
		{"a required field", "services/valkey/add", "nodeAffinityTags:", required, nil, true},
	} {
		t.Run(row.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "valkey.yaml")
			if err := os.WriteFile(path, []byte("name: cache\nreplicas: 0\n"+row.line+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			cmd := &cobra.Command{}
			cmd.Flags().StringP("file", "f", path, "")
			body, err := collectInput(cmd, nil, manifest.Command{Command: row.command, Input: &manifest.Input{
				Fields: []manifest.Field{{Name: "name", Type: "string"}, {Name: "replicas", Type: "integer"}, row.field},
			}})
			if err != nil {
				t.Fatal(err)
			}
			got, sent := body["nodeAffinityTags"]
			if sent != row.sent || !reflect.DeepEqual(got, row.want) || body["replicas"] != 0 {
				t.Errorf("body = %#v, want sent %v with %#v", body, row.sent, row.want)
			}
		})
	}
}
