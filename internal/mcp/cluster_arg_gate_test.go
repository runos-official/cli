package mcp

import (
	"strings"
	"testing"
)

// The cluster refusal on the paths that no built tool list covers: the static tools that
// declare no cid, the bootstrap gate, and a static confirm guard that no tool has today.

// A cid that names no cluster is refused also on a tool that declares none (ruling K1).
func TestStaticToolsWithoutCIDRefuseABadOne(t *testing.T) {
	for _, tool := range []string{"jobs_follow", manifestUpdateToolName} {
		t.Run(tool, func(t *testing.T) {
			f := newClusterArgFixture(t, savedCluster)
			s := f.server(clusterArgManifest(), "read", savedCluster)
			text := assertClusterRefusal(t, f, callTool(t, s, tool, map[string]any{"job_id": "x1", "cid": ""}))
			assertToolHolds(t, text, "applies no default cluster")
		})
	}
}

// A static tool that declares its own confirm guard and takes a cluster must name it. No
// static tool declares confirm today, so the tools of this test are invented.
func TestStaticToolWithAConfirmGuardMustNameTheCluster(t *testing.T) {
	cid, confirm := Property{Type: "string"}, Property{Type: "boolean"}
	tool := func(properties map[string]Property) []Tool {
		return []Tool{{Name: "invented", InputSchema: InputSchema{Properties: properties}}}
	}
	tests := []struct {
		name        string
		tools       []Tool
		wantRefusal bool
	}{
		{"cluster and confirm guard", tool(map[string]Property{"cid": cid, confirmArgName: confirm}), true},
		{"cluster and no guard", tool(map[string]Property{"cid": cid}), false},
		{"guard and no cluster", tool(map[string]Property{confirmArgName: confirm}), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv("RUNOS_CLUSTER_ID", "")
			_, err := resolveClusterArg(map[string]any{confirmArgName: true}, staticClusterRule(tt.tools, "invented"))
			if tt.wantRefusal != (err != nil) {
				t.Errorf("error = %v, want a refusal: %v", err, tt.wantRefusal)
			}
		})
	}
}

// A cid refusal on mcp_bootstrap is a fault of the caller. It must not count as a failed
// bootstrap, which opens the documentation gate for every later call.
func TestRefusedCIDOnBootstrapKeepsTheGateShut(t *testing.T) {
	f := newClusterArgFixture(t, savedCluster)
	m := clusterArgManifest()
	s := NewServer(m, NewCommandExecutor(m, f.url), "test", "write")

	assertClusterRefusal(t, f, callTool(t, s, bootstrapToolName, map[string]any{"cid": ""}))

	next := callTool(t, s, "clusters_delete", map[string]any{"cid": namedCluster, "confirm": true})
	if !next.IsError || !strings.Contains(next.Content[0].Text, "You must call the mcp_bootstrap tool") {
		t.Errorf("the call after the refusal = (error %v) %q, want the bootstrap gate", next.IsError, next.Content[0].Text)
	}
	if sent := f.sent(); len(sent) != 0 {
		t.Errorf("sent %q", sent)
	}
}
