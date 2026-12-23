package mcp

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/config"
	"github.com/runos-official/cli/internal/manifest"
)

// FCR 3285: the tools that start a runos program did not pass the check of the executor. After a
// switch of the environment they acted in the new one, while every other tool refused.
func TestEveryToolRefusesAfterTheAPIChanged(t *testing.T) {
	seen := map[string]bool{}
	for _, category := range toolCategories {
		f := newClusterArgFixture(t, savedCluster)
		s := f.server(clusterArgManifest(), category, savedCluster)
		reloader := &fakeReloader{serverVersion: "2.0.0", updated: &manifest.Manifest{Version: "2.0.0"}}
		s.SetManifestReloader(reloader)
		tools := s.buildTools()
		save := func(address string) {
			cfg := &config.Config{ConductorURL: address, AccountID: "acct1", APIKey: "test-token", DefaultClusterID: savedCluster}
			if err := cfg.Save(); err != nil {
				t.Fatal(err)
			}
		}
		save("https://other.example.test")
		for _, tool := range tools {
			args := cidTool{category: category, tool: tool}.arguments()
			if _, ok := tool.InputSchema.Properties["cid"]; ok {
				args["cid"] = namedCluster
			}
			result := callTool(t, s, tool.Name, args)
			if text := result.Content[0].Text; !result.IsError || !strings.Contains(text, "Restart this MCP server") {
				t.Errorf("%s/%s was not refused: %s", category, tool.Name, text)
			}
			seen[tool.Name] = true
		}
		if s.refreshManifestIfDrifted() || reloader.versionCalls+reloader.updateCalls != 0 {
			t.Errorf("%s: the command list was asked of the old API", category)
		}
		if starts, sent := f.starts(t), f.sent(); len(starts)+len(sent) != 0 {
			t.Errorf("%s: started %q, sent %q, want nothing", category, starts, sent)
		}

		// The switch back needs no restart.
		save(f.url)
		if result := callTool(t, s, manifestUpdateToolName, map[string]any{}); result.IsError || reloader.updateCalls != 1 {
			t.Errorf("%s: after the switch back: %s", category, result.Content[0].Text)
		}
	}
	for _, name := range []string{"deploy", "run", "apps_pull", "apps_diff", "apps_sync", "services_pull", "services_diff", "services_sync", "jobs_follow", manifestUpdateToolName} {
		if !seen[name] {
			t.Errorf("%s was not tried; tried: %q", name, slices.Sorted(maps.Keys(seen)))
		}
	}
}
