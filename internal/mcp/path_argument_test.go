package mcp

import (
	"net/http"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/manifest"
)

// FCR 3280: a path argument that names no one target reached the URL, as an empty segment or as
// "a,b". The call is refused before a request, as the command line refuses it.
func TestAPathArgumentThatNamesNoTargetSendsNothing(t *testing.T) {
	m := &manifest.Manifest{Commands: []manifest.Command{{
		Command: "services/postgresql/{id}/delete", Method: http.MethodDelete,
		Endpoint: "/:aid/:cid/services/postgresql/:id", MCP: []string{"write"},
		Input: &manifest.Input{Fields: []manifest.Field{{Name: "id", Type: "string", Required: true}, {Name: "force", Type: "boolean"}}},
	}}}
	for name, tc := range map[string]struct {
		args map[string]any
		want string // the path of the one request, or "" for a refusal
	}{
		"null":                     {map[string]any{"id": nil}, ""},
		"empty":                    {map[string]any{"id": ""}, ""},
		"blanks":                   {map[string]any{"id": "  "}, ""},
		"a list":                   {map[string]any{"id": []any{"a", "b"}}, ""},
		"a map":                    {map[string]any{"id": map[string]any{"k": "a"}}, ""},
		"missing":                  {map[string]any{}, ""},
		"an id":                    {map[string]any{"id": "ab123"}, "/services/postgresql/ab123"},
		"a number":                 {map[string]any{"id": 42}, "/services/postgresql/42"},
		"the name of the entity":   {map[string]any{"postgresql_id": "ab123"}, "/services/postgresql/ab123"},
		"another field may be odd": {map[string]any{"id": "ab123", "force": nil}, "/services/postgresql/ab123"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newClusterArgFixture(t, savedCluster)
			tc.args["cid"], tc.args["confirm"] = "abc123", true
			_, err := NewCommandExecutor(m, f.url).Execute("services_postgresql_delete", tc.args)
			sent := f.sent()
			if tc.want != "" {
				if err != nil || len(sent) != 1 || !strings.Contains(sent[0], tc.want) {
					t.Errorf("err = %v, sent = %v, want one request to %s", err, sent, tc.want)
				}
				return
			}
			if err == nil || !strings.HasPrefix(err.Error(), "id names no target") || len(sent) != 0 {
				t.Errorf("err = %v, sent = %v, want a refusal that names id", err, sent)
			}
		})
	}
}
