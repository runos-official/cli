package dynacmd

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/manifest"
	"github.com/spf13/cobra"
)

// pagedCommand declares every kind of input that a body can give to a list.
var pagedCommand = manifest.Command{
	Endpoint: "/:aid/:cid/things/:thingId",
	Input: &manifest.Input{
		Fields: []manifest.Field{
			{Name: "thingId", Type: "string", Positional: true}, {Name: "cid", Type: "string"},
			{Name: "ownerKind", Type: "string"}, {Name: "pageSize", Type: "integer", Default: 50},
			{Name: "tags", Type: "array", Format: "key_value", Default: []any{}}, {Name: "labels", Type: "object"},
			{Name: "cursor", Type: "string"},
		},
		Flags: []manifest.Flag{{Name: "includeOld"}},
	},
}

func pagedCobra(t *testing.T, set map[string][]string) *cobra.Command {
	t.Helper()
	c := &cobra.Command{Use: "list"}
	for _, name := range []string{"file", "thing-id", "cid", "owner-kind", "cursor"} {
		c.Flags().String(name, "", "")
	}
	c.Flags().StringArray("tags", nil, "")
	c.Flags().StringArray("labels", nil, "")
	c.Flags().Bool("include-old", false, "")
	c.Flags().Bool("yes", false, "")
	for name, values := range set {
		for _, value := range values {
			if err := c.Flags().Set(name, value); err != nil {
				t.Fatal(err)
			}
		}
	}
	return c
}

// A body that cannot be read again goes into the next-page command whole, so that every kind
// of input keeps its form (finding 2362). A body file that can be read again stays a file.
func TestNextPageCommandCarriesTheInputsThatOnlyTheBodyHolds(t *testing.T) {
	regular := filepath.Join(t.TempDir(), "body.yaml")
	if err := os.WriteFile(regular, []byte("ownerKind: cluster\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	everything := map[string]any{
		"thingId": "t1", "cid": "other", "ownerKind": "cluster", "pageSize": 50, "includeOld": true,
		"tags":   []any{map[string]any{"key": "a", "value": "b<c"}},
		"labels": map[string]any{"team": "core"}, "cursor": "old",
	}
	tests := []struct {
		name   string
		args   []string
		set    map[string][]string
		inputs map[string]any
		want   string
	}{
		{
			name: "every kind of input from standard input", set: map[string][]string{"file": {"-"}}, inputs: everything,
			want: `Next page: printf '%s' '{"cid":"other","includeOld":true,"labels":{"team":"core"},"ownerKind":"cluster","tags":[{"key":"a","value":"b<c"}],"thingId":"t1"}' | list --file - --cursor 'next'`,
		},
		{
			name: "arguments and set flags are not repeated in the body", args: []string{"t1"},
			set:    map[string][]string{"file": {"/dev/stdin"}, "owner-kind": {"service"}, "include-old": {"false"}, "cursor": {"old"}, "yes": {"true"}},
			inputs: map[string]any{"thingId": "t1", "ownerKind": "service", "includeOld": false, "pageSize": 10, "cursor": "old"},
			want:   `Next page: printf '%s' '{"pageSize":10}' | list 't1' --include-old=false --owner-kind 'service' --file - --cursor 'next'`,
		},
		{
			name: "a body that adds nothing", args: []string{"t1"}, set: map[string][]string{"file": {"-"}},
			inputs: map[string]any{"thingId": "t1", "pageSize": 50, "tags": []any{}, "includeOld": false},
			want:   `Next page: list 't1' --cursor 'next'`,
		},
		{
			name: "repeated flags without a body", set: map[string][]string{"tags": {"a b", "c"}, "include-old": {"false"}},
			want: `Next page: list --include-old=false --tags 'a b' --tags 'c' --cursor 'next'`,
		},
		{
			name: "a body file that can be read again", set: map[string][]string{"file": {regular}},
			inputs: map[string]any{"ownerKind": "cluster"},
			want:   `Next page: list --file '` + regular + `' --cursor 'next'`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out strings.Builder
			printNextPage(&out, pagedCobra(t, tt.set), tt.args, pagedCommand, tt.inputs, []byte(`{"nextCursor":"next"}`))
			if out.String() != tt.want+"\n" {
				t.Errorf("got  %q\nwant %q", out.String(), tt.want+"\n")
			}
		})
	}
}

// A pipe gives its content once, as standard input does.
func TestNextPageCommandDoesNotNameAPipe(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no /dev/fd on windows")
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close(); _ = w.Close() })
	path := fmt.Sprintf("/dev/fd/%d", r.Fd())
	var out strings.Builder
	printNextPage(&out, pagedCobra(t, map[string][]string{"file": {path}}), nil, pagedCommand,
		map[string]any{"ownerKind": "cluster"}, []byte(`{"nextCursor":"next"}`))
	if want := `Next page: printf '%s' '{"ownerKind":"cluster"}' | list --file - --cursor 'next'` + "\n"; out.String() != want {
		t.Errorf("got  %q\nwant %q", out.String(), want)
	}
}

// A body that has no JSON form gets no command that would silently change the call.
func TestNextPageOfABodyThatCannotBeWritten(t *testing.T) {
	var out strings.Builder
	printNextPage(&out, pagedCobra(t, map[string][]string{"file": {"-"}}), nil, pagedCommand,
		map[string]any{"labels": map[any]any{1: "x"}}, []byte(`{"nextCursor":"next"}`))
	assertHolds(t, out.String(), "More pages exist", "cannot be written into a command", "--cursor 'next'")
	assertLacks(t, out.String(), "Next page:")
}

// The commands that name a deletion take the integration from the body file too.
func TestAcceptedDeleteFromABodyFileNamesTheIntegration(t *testing.T) {
	c := newBackupFixture(t)
	c.Accept("del-1", "11111111-1111-4111-8111-111111111111")
	file := filepath.Join(t.TempDir(), "delete.yaml")
	if err := os.WriteFile(file, []byte("integrationId: intg1\nownerKind: cluster\nownerId: abc123\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run := runBackupCLI(t, c, "integrations", "backup-files", "delete", "-f", file, "--yes")
	if run.err != nil {
		t.Fatal(run.err)
	}
	assertHolds(t, run.stdout, "Read the result: runos integrations backup-deletions show 'intg1' 'del-1'")
}
