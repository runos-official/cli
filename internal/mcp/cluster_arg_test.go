package mcp

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/backupfixture"
	"github.com/runos-official/cli/internal/dynacmd"
)

// An MCP call never acts on a guessed cluster (findings 488 and 501, FCR 3275).

// Story 640 criterion 1: the reproduction of finding 501.
func TestMCPClusterDeleteWithAnEmptyCIDSendsNothing(t *testing.T) {
	c, e := newMCPBackupFixture(t)
	_, err := e.Execute(mcpClusterTool, map[string]any{"cid": "", "confirm": true, "deleteBackups": true})
	if err == nil {
		t.Error("the call with an empty cid was accepted")
	}
	if sent := append(c.Requests(http.MethodDelete, "/"), c.Requests(http.MethodPost, "/")...); len(sent) != 0 {
		t.Errorf("the call sent %v", sent)
	}
}

// Criterion 5: no owner delete and no delete by owner.
func TestMCPOwnerDeletesWithoutAClusterSendNothing(t *testing.T) {
	shapes := invalidCIDs()
	for tool, base := range map[string]map[string]any{
		mcpClusterTool: {"confirm": true, "deleteBackups": true},
		mcpServiceTool: {"id": backupfixture.ServiceID, "confirm": true, "deleteBackups": true},
	} {
		check := func(label string, cid any, present bool) {
			t.Run(tool+"/"+label, func(t *testing.T) {
				c, e := newMCPBackupFixture(t)
				args := map[string]any{}
				for k, v := range base {
					args[k] = v
				}
				if present {
					args["cid"] = cid
				}
				if _, err := e.Execute(tool, args); err == nil || !strings.Contains(err.Error(), "cid names no cluster") {
					t.Errorf("error = %v, want the cluster refusal", err)
				}
				if sent := c.Requests(http.MethodDelete, "/"); len(sent) != 0 {
					t.Errorf("sent DELETE %v", sent)
				}
				if sent := c.DeleteRequests(); len(sent) != 0 {
					t.Errorf("sent backup deletes %v", sent)
				}
			})
		}
		for label, cid := range shapes {
			check(label, cid, true)
		}
		check("absent", nil, false)
	}
}

// The set that criteria 2 to 4 cover comes from the built tool lists. The assertions here
// guard the derivation: a helper that finds nothing would make every other test pass.
func TestClusterArgumentToolSet(t *testing.T) {
	f := newClusterArgFixture(t, savedCluster)
	tools := cidTools(t, f, clusterArgManifest(), savedCluster)
	names := cidToolNames(tools)
	for _, want := range []string{
		"read/apps_show", "read/vm-usage", "read/apps_pull", "read/apps_diff", "read/apps_list_previous_uploads",
		"read/services_pull", "read/services_diff", "sensitive_read/services_postgresql_credentials",
		"write/clusters_delete", "write/services_postgresql_delete", "write/services_valkey_clear-cache",
		"write/cluster-domains_add", "write/apps_sync", "write/services_sync", "write/services_harbor_build-image",
		"sensitive_write/deploy", "sensitive_write/run", "sensitive_write/maintenance-scripts_probe_run",
	} {
		if !slices.Contains(names, want) {
			t.Errorf("the set lacks %s: %v", want, names)
		}
	}
}

// A static tool that passes a cluster to its subprocess declares cid, so it is in the set.
func TestStaticToolsThatPassAClusterDeclareCID(t *testing.T) {
	f := newClusterArgFixture(t, savedCluster)
	m := clusterArgManifest()
	for _, category := range toolCategories {
		s := f.server(m, category, savedCluster)
		for _, tool := range s.buildTools() {
			if staticToolGroup(tool.Name) == nil && tool.Name != "deploy" {
				continue
			}
			args := cidTool{category: category, tool: tool}.arguments()
			args["cid"] = namedCluster
			before := len(f.starts(t))
			callTool(t, s, tool.Name, args)
			started := f.starts(t)[before:]
			if len(started) != 1 {
				t.Errorf("%s started %d subprocesses, want 1", tool.Name, len(started))
				continue
			}
			_, declares := tool.InputSchema.Properties["cid"]
			if passes := strings.Contains(started[0], "--cid "+namedCluster); passes != declares {
				t.Errorf("%s: declares cid = %v, passes it = %v (%s)", tool.Name, declares, passes, started[0])
			}
		}
	}
}

// emptyDeclaredTool is the one tool of the fixture that accepts cid="" (ruling K1a).
const emptyDeclaredTool = "write/" + emptyDeclaredName

// Criteria 2 and 6: a cid that names no cluster stops every tool that declares cid.
func TestEveryCIDToolRefusesACIDThatNamesNoCluster(t *testing.T) {
	m := clusterArgManifest()
	for _, tool := range cidTools(t, newClusterArgFixture(t, savedCluster), m, savedCluster) {
		for label, cid := range invalidCIDs() {
			if tool.name() == emptyDeclaredTool && label == "empty" {
				continue
			}
			t.Run(tool.name()+"/"+label, func(t *testing.T) {
				f := newClusterArgFixture(t, savedCluster)
				args := tool.arguments()
				args["cid"] = cid
				assertClusterRefusal(t, f, callTool(t, f.server(m, tool.category, savedCluster), tool.tool.Name, args))
			})
		}
	}
}

// Criterion 3: a destructive call on a cluster names its cluster.
func TestDestructiveCallsMustNameTheCluster(t *testing.T) {
	m := clusterArgManifest()
	covered := 0
	for _, tool := range cidTools(t, newClusterArgFixture(t, savedCluster), m, savedCluster) {
		args, destructive := tool.destructiveArguments()
		if !destructive || (tool.command != nil && !dynacmd.AddressesCluster(*tool.command)) {
			continue
		}
		covered++
		for _, saved := range []string{savedCluster, ""} {
			t.Run(tool.name()+"/default="+saved, func(t *testing.T) {
				f := newClusterArgFixture(t, saved)
				result := callTool(t, f.server(m, tool.category, saved), tool.tool.Name, cloneArgs(args))
				text := assertClusterRefusal(t, f, result)
				assertToolHolds(t, text, "explicit")
				if saved != "" {
					assertToolHolds(t, text, "The default cluster is "+saved)
				} else {
					assertToolHolds(t, text, "clusters_list")
					if strings.Contains(text, "The default cluster is") {
						t.Errorf("the refusal names a default cluster that does not exist: %s", text)
					}
				}
			})
		}
	}
	if covered != 4 {
		t.Errorf("covered %d destructive cluster tools, want the 4 of the fixture", covered)
	}
}

func assertClusterRefusal(t *testing.T, f *clusterArgFixture, result CallToolResult) string {
	t.Helper()
	text := result.Content[0].Text
	if !result.IsError || !strings.Contains(text, "cid names no cluster, because") {
		t.Errorf("result = (error %v) %q, want the cluster refusal", result.IsError, text)
	}
	if sent := f.sent(); len(sent) != 0 {
		t.Errorf("the call sent %q", sent)
	}
	if started := f.starts(t); len(started) != 0 {
		t.Errorf("the call started %q", started)
	}
	return text
}

// Criterion 7: the text says why, and what to send instead.
func TestClusterRefusalText(t *testing.T) {
	tests := []struct {
		name, tool, category, saved string
		args                        map[string]any
		want, unwanted              []string
	}{
		{
			name: "read with an empty cid", tool: "apps_show", category: "read", saved: savedCluster,
			args: map[string]any{"id": "x1", "cid": ""},
			want: []string{"because it is an empty string", "leave cid out to use the default cluster"},
		},
		{
			name: "read with null", tool: "apps_show", category: "read", saved: savedCluster,
			args: map[string]any{"id": "x1", "cid": nil},
			want: []string{"because it is null"},
		},
		{
			name: "a number", tool: "apps_show", category: "read", saved: savedCluster,
			args: map[string]any{"id": "x1", "cid": 90817},
			want: []string{"because it is a number"}, unwanted: []string{"90817"},
		},
		{
			name: "a boolean", tool: "apps_show", category: "read", saved: savedCluster,
			args: map[string]any{"id": "x1", "cid": false},
			want: []string{"because it is a boolean"},
		},
		{
			name: "a list", tool: "apps_show", category: "read", saved: savedCluster,
			args: map[string]any{"id": "x1", "cid": []any{"zz-secret"}},
			want: []string{"because it is a list"}, unwanted: []string{"zz-secret"},
		},
		{
			name: "a map", tool: "apps_show", category: "read", saved: savedCluster,
			args: map[string]any{"id": "x1", "cid": map[string]any{"k": "zz-secret"}},
			want: []string{"because it is a map"}, unwanted: []string{"zz-secret"},
		},
		{
			name: "free text", tool: "apps_show", category: "read", saved: savedCluster,
			args: map[string]any{"id": "x1", "cid": "abc123 def456"},
			want: []string{"because it is not a cluster id", "invalid character"},
		},
		{
			// The YAML file names the cluster of these tools, so the default must not be promised (FCR 3287).
			name: "static read", tool: "apps_pull", category: "read", saved: savedCluster,
			args: map[string]any{"cid": ""},
			want: []string{"leave cid out", "the cluster that its YAML file names"}, unwanted: []string{"to use the default cluster"},
		},
		{
			// The default cluster never fills a filter, so the text must not promise it.
			name: "account filter", tool: "vm-usage", category: "read", saved: savedCluster,
			args: map[string]any{"cid": ""},
			want: []string{"leave cid out", "applies no default cluster"}, unwanted: []string{"to use the default cluster"},
		},
		{
			name: "destructive with an empty cid", tool: "clusters_delete", category: "write", saved: savedCluster,
			args: map[string]any{"cid": "", "confirm": true},
			want: []string{"because it is an empty string", "explicit cid argument", "The default cluster is dflt1; pass it as cid if that is the target."},
		},
		{
			name: "destructive with no cid", tool: "clusters_delete", category: "write", saved: savedCluster,
			args: map[string]any{"confirm": true},
			want: []string{"because it is absent", "explicit cid argument", "dflt1"},
		},
		{
			// The cluster comes first: there is no target to confirm yet.
			name: "unconfirmed destructive with no cid", tool: "clusters_delete", category: "write", saved: savedCluster,
			args: map[string]any{},
			want: []string{"because it is absent"}, unwanted: []string{"confirm=true"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newClusterArgFixture(t, tt.saved)
			result := callTool(t, f.server(clusterArgManifest(), tt.category, tt.saved), tt.tool, tt.args)
			text := assertClusterRefusal(t, f, result)
			assertToolHolds(t, text, tt.want...)
			for _, unwanted := range tt.unwanted {
				if strings.Contains(text, unwanted) {
					t.Errorf("the refusal holds %q: %s", unwanted, text)
				}
			}
		})
	}
}

// Criterion 8: what stays as it was.
func TestValidClusterArgumentsStillAddressTheirCluster(t *testing.T) {
	tests := []struct {
		name, tool, category, saved string
		args                        map[string]any
		wantRequest, wantStart      string
		wantError                   string
	}{
		{name: "an id", tool: "apps_show", category: "read", saved: savedCluster,
			args: map[string]any{"id": "x1", "cid": namedCluster}, wantRequest: "GET /acct1/abc123/apps/x1 "},
		{name: "the display form", tool: "apps_show", category: "read", saved: savedCluster,
			args: map[string]any{"id": "x1", "cid": "abc123 (My cluster)"}, wantRequest: "GET /acct1/abc123/apps/x1 "},
		{name: "a display name with parentheses", tool: "clusters_delete", category: "write", saved: savedCluster,
			args: map[string]any{"cid": "abc123 (Lab (old))", "confirm": true}, wantRequest: "DELETE /acct1/clusters/abc123?deleteBackups=false "},
		{name: "a destructive call that names the default", tool: "services_valkey_clear-cache", category: "write", saved: savedCluster,
			args: map[string]any{"id": "x1", "cid": savedCluster, "confirm": true}, wantRequest: "POST /acct1/dflt1/services/valkey/x1/clear-cache "},
		{name: "a read with no cid", tool: "apps_show", category: "read", saved: savedCluster,
			args: map[string]any{"id": "x1"}, wantRequest: "GET /acct1/dflt1/apps/x1 "},
		{name: "a read with no cid and no default", tool: "apps_show", category: "read",
			args: map[string]any{"id": "x1"}, wantError: "cluster ID required"},
		{name: "a conditional command that reads, with no cid", tool: "maintenance-scripts_probe_run", category: "sensitive_write", saved: savedCluster,
			args: map[string]any{}, wantRequest: `POST /acct1/dflt1/maintenance-scripts/probe/run {"loadDriver":"false"}`},
		{name: "an account filter", tool: "vm-usage", category: "read", saved: savedCluster,
			args: map[string]any{"cid": "abc123 (My cluster)"}, wantRequest: "GET /acct1/vm-usage?cid=abc123 "},
		{name: "an account call with no cid", tool: "vm-usage", category: "read", saved: savedCluster,
			args: map[string]any{}, wantRequest: "GET /acct1/vm-usage "},
		{name: "a body field", tool: "cluster-domains_add", category: "write", saved: savedCluster,
			args: map[string]any{"cid": "abc123 (My cluster)"}, wantRequest: `POST /acct1/cluster-domains {"cid":"abc123"}`},
		{name: "an unconfirmed destructive call that names its cluster", tool: "clusters_delete", category: "write", saved: savedCluster,
			args: map[string]any{"cid": namedCluster}, wantError: "is destructive and cannot be undone"},
		{name: "a static tool with the display form", tool: "run", category: "sensitive_write", saved: savedCluster,
			args:      map[string]any{"cid": "abc123 (My cluster)", "app": "x1", "sha": "x1", "command": []any{"x1"}},
			wantStart: "run --app x1 --sha x1 --cid abc123 -y -- x1"},
		{name: "a static tool with no cid", tool: "apps_pull", category: "read", saved: savedCluster,
			args: map[string]any{}, wantStart: "apps pull --json"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newClusterArgFixture(t, tt.saved)
			result := callTool(t, f.server(clusterArgManifest(), tt.category, tt.saved), tt.tool, tt.args)
			text := result.Content[0].Text
			if (tt.wantError != "") != result.IsError || !strings.Contains(text, tt.wantError) {
				t.Fatalf("result = (error %v) %q, want error %q", result.IsError, text, tt.wantError)
			}
			if got := strings.Join(f.sent(), "\n"); got != tt.wantRequest {
				t.Errorf("requests = %q, want %q", got, tt.wantRequest)
			}
			if got := strings.Join(f.starts(t), "\n"); got != tt.wantStart {
				t.Errorf("subprocess = %q, want %q", got, tt.wantStart)
			}
		})
	}
}

// Criterion 4: only an always destructive tool on a cluster endpoint changes its schema.
func TestSchemaRequiresCIDOfAlwaysDestructiveClusterTools(t *testing.T) {
	m := clusterArgManifest()
	always := []string{"write/clusters_delete", "write/services_postgresql_delete", "write/services_valkey_clear-cache"}
	for _, saved := range []string{savedCluster, ""} {
		var marked []string
		for _, tool := range cidTools(t, newClusterArgFixture(t, saved), m, saved) {
			required := slices.Contains(tool.tool.InputSchema.Required, "cid")
			description := tool.tool.InputSchema.Properties["cid"].Description
			if description == "Cluster id. Required: a destructive call never uses the default cluster." {
				marked = append(marked, tool.name())
				if !required {
					t.Errorf("default=%q: %s does not require cid", saved, tool.name())
				}
				continue
			}
			if tool.command == nil {
				if required {
					t.Errorf("default=%q: the static tool %s requires cid", saved, tool.name())
				}
				continue
			}
			wantDescription, wantRequired := cidDescription(saved != ""), saved == ""
			if !dynacmd.AddressesCluster(*tool.command) {
				wantRequired = false
			}
			for _, field := range tool.command.Input.Fields {
				if field.Name == "cid" {
					wantDescription, wantRequired = field.Description, wantRequired || field.Required
				}
			}
			if description != wantDescription || required != wantRequired {
				t.Errorf("default=%q: %s cid = (required %v) %q, want (required %v) %q",
					saved, tool.name(), required, description, wantRequired, wantDescription)
			}
		}
		slices.Sort(marked)
		if !slices.Equal(marked, always) {
			t.Errorf("default=%q: tools marked = %v, want %v", saved, marked, always)
		}
	}
}
