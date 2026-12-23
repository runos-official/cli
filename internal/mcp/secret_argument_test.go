package mcp

import (
	"strings"
	"testing"
)

// FCR 3173, the MCP path: a RunOS secret in place of an id went into the address of the request.
func TestAToolCallNeverSendsASecretAsAnID(t *testing.T) {
	secret := "runos" + "_key_12345678-90ab-cdef-1234-567890abcdef." + strings.Repeat("A", 43)
	for name, tc := range map[string]struct {
		category, tool string
		args           map[string]any
		sent           bool
	}{
		"the id":                      {"read", "apps_show", map[string]any{"id": secret}, false},
		"the id by its entity name":   {"read", "apps_show", map[string]any{"app_id": secret}, false},
		"the id inside other text":    {"read", "apps_show", map[string]any{"id": "x-" + secret}, false},
		"an unconfirmed delete":       {"write", "services_postgresql_delete", map[string]any{"id": secret, "cid": namedCluster}, false},
		"the cluster":                 {"read", "apps_show", map[string]any{"id": "x1", "cid": secret}, false},
		"the cluster of a static one": {"read", "apps_pull", map[string]any{"cid": secret}, false},
		"the cluster to delete":       {"write", "clusters_delete", map[string]any{"cid": secret, "confirm": true}, false},
		"a real id":                   {"read", "apps_show", map[string]any{"id": "x1"}, true},
	} {
		t.Run(name, func(t *testing.T) {
			f := newClusterArgFixture(t, savedCluster)
			result := callTool(t, f.server(clusterArgManifest(), tc.category, savedCluster), tc.tool, tc.args)
			text, reached := result.Content[0].Text, len(f.sent())+len(f.starts(t)) > 0
			if reached != tc.sent || result.IsError == tc.sent {
				t.Fatalf("sent = %v, error = %v, want sent %v", reached, result.IsError, tc.sent)
			}
			if !tc.sent && (!strings.Contains(text, "RunOS secret") || strings.Contains(text, "567890abcdef")) {
				t.Errorf("the refusal does not say why, or shows the value: %s", strings.ReplaceAll(text, secret, "<the secret>"))
			}
		})
	}
}
