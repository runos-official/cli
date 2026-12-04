package mcp

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/runos-official/cli/internal/config"
	"github.com/runos-official/cli/internal/dynacmd"
	"github.com/runos-official/cli/internal/manifest"
)

// The fixture of the cluster argument tests: a manifest that holds every way a tool takes
// cid, a loopback fake that records each request, and a stand-in for the runos binary that
// records each subprocess start. Every id is invented.

const (
	savedCluster = "dflt1"
	namedCluster = "abc123"
)

var toolCategories = []string{"read", "sensitive_read", "write", "sensitive_write"}

func clusterArgManifest() *manifest.Manifest {
	id := manifest.Field{Name: "id", Type: "string", Positional: true, Required: true}
	cid := manifest.Field{Name: "cid", Type: "string", Description: "The cluster."}
	positionalCID := manifest.Field{Name: "cid", Type: "string", Positional: true, Required: true, Description: "The cluster to delete."}
	deleteBackups := manifest.Field{Name: "deleteBackups", Type: "boolean", Default: false}
	command := func(path, method, endpoint, category string, fields ...manifest.Field) manifest.Command {
		return manifest.Command{
			Command: path, Method: method, Endpoint: endpoint, MCP: []string{category},
			Input: &manifest.Input{Fields: fields},
		}
	}
	probe := command("maintenance-scripts/probe/run", http.MethodPost, "/:aid/:cid/maintenance-scripts/probe/run",
		"sensitive_write", manifest.Field{Name: "loadDriver", Type: "string", Default: "false"})
	probe.ReadOnlyUnless = &manifest.ReadOnlyUnless{Field: "loadDriver", Values: []string{"true"}}
	requiredCID := manifest.Field{Name: "cid", Type: "string", Required: true, Description: "The cluster."}
	// A body field whose empty value the manifest declares (ruling K1a), and the same mark on a
	// cluster endpoint, where it gives no exception.
	clearableCID := manifest.Field{Name: "cid", Type: "string", Required: true, AllowEmpty: true, Description: "Cluster id, or empty to clear."}
	sid := manifest.Field{Name: "sid", Type: "string", Positional: true, Required: true}
	// A cid field of a cluster endpoint is positional, as in the Conductor manifest.
	clearablePathCID := clearableCID
	clearablePathCID.Positional = true
	return &manifest.Manifest{Version: "1.0.0", Commands: []manifest.Command{
		{Command: "mcp/bootstrap", Method: http.MethodGet, Endpoint: "/mcp/bootstrap"},
		command("apps/show", http.MethodGet, "/:aid/:cid/apps/:id", "read", id),
		command("services/postgresql/{id}/credentials", http.MethodGet, "/:aid/:cid/services/postgresql/:id/credentials", "sensitive_read", id),
		command("clusters/delete", http.MethodDelete, "/:aid/clusters/:cid", "write", positionalCID, deleteBackups),
		command("services/postgresql/{id}/delete", http.MethodDelete, "/:aid/:cid/services/postgresql/:id", "write", id, deleteBackups),
		command("services/valkey/{id}/clear-cache", http.MethodPost, "/:aid/:cid/services/valkey/:id/clear-cache", "write", id),
		probe,
		command("vm-usage", http.MethodGet, "/:aid/vm-usage", "read", cid),
		command("cluster-domains/add", http.MethodPost, "/:aid/cluster-domains", "write", cid, manifest.Field{Name: "zone", Type: "string"}),
		command("domains/add", http.MethodPost, "/:aid/domains", "write", requiredCID),
		command("provider/servers/metal3-cluster", http.MethodPost, "/:aid/provider/servers/:sid/metal3-cluster", "write", sid, clearableCID),
		command("services/valkey/{id}/label", http.MethodPost, "/:aid/:cid/services/valkey/:id/label", "write", id, clearablePathCID),
		{Command: "deploy", Method: http.MethodPost, Endpoint: "/:aid/:cid/apps/prepare", MCP: []string{"sensitive_write"}},
	}}
}

type clusterArgFixture struct {
	url string

	mu       sync.Mutex
	requests []string
	startLog string
}

// newClusterArgFixture gives the test its own HOME, a fake API and a recording runos binary.
// defaultCID is the saved default cluster, or "" for none.
func newClusterArgFixture(t *testing.T, defaultCID string) *clusterArgFixture {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the subprocess recorder is a shell script")
	}
	f := &clusterArgFixture{startLog: filepath.Join(t.TempDir(), "starts")}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.requests = append(f.requests, r.Method+" "+r.URL.RequestURI()+" "+string(body))
		f.mu.Unlock()
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(server.Close)
	f.url = server.URL

	t.Setenv("HOME", t.TempDir())
	for _, name := range []string{"RUNOS_API_KEY", "RUNOS_API_URL", "RUNOS_ACCOUNT_ID", "RUNOS_CLUSTER_ID"} {
		t.Setenv(name, "")
	}
	cfg := &config.Config{ConductorURL: f.url, AccountID: "acct1", APIKey: "test-token", DefaultClusterID: defaultCID}
	if err := cfg.Save(); err != nil {
		t.Fatalf("save the config: %v", err)
	}

	recorder := filepath.Join(t.TempDir(), "runos")
	script := "#!/bin/sh\necho \"$*\" >> '" + f.startLog + "'\n"
	if err := os.WriteFile(recorder, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	useRunosBinary(t, recorder)
	return f
}

func (f *clusterArgFixture) sent() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.requests)
}

// starts returns the argv line of each subprocess that a tool started.
func (f *clusterArgFixture) starts(t *testing.T) []string {
	t.Helper()
	data, err := os.ReadFile(f.startLog)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(data)), "\n")
}

// server is a server of one category whose documentation gates are open.
func (f *clusterArgFixture) server(m *manifest.Manifest, category, defaultCID string) *Server {
	s := NewServer(m, NewCommandExecutor(m, f.url), "test", category)
	s.SetDefaultClusterID(defaultCID)
	s.bootstrapped = true
	s.topicsRead = map[string]struct{}{bootstrapTopicKey: {}}
	return s
}

// cidTool is one tool that declares cid. command is nil for a static tool.
type cidTool struct {
	category string
	tool     Tool
	command  *manifest.Command
}

func (c cidTool) name() string { return c.category + "/" + c.tool.Name }

// arguments fills every required argument except cid, so that nothing but cid can stop the
// call. A destructive call gets confirm=true and the option that deletes backup files.
func (c cidTool) arguments() map[string]any {
	args := map[string]any{}
	for _, name := range c.tool.InputSchema.Required {
		switch c.tool.InputSchema.Properties[name].Type {
		case "array":
			args[name] = []any{"x1"}
		case "boolean":
			args[name] = true
		default:
			args[name] = "x1"
		}
	}
	for _, name := range []string{confirmArgName, "deleteBackups"} {
		if _, ok := c.tool.InputSchema.Properties[name]; ok {
			args[name] = true
		}
	}
	delete(args, "cid")
	return args
}

// destructiveArguments returns the arguments of a destructive call of the tool, and false for
// a tool that has none. A manifest command is judged by the one classifier; a static tool is
// destructive when it declares its own confirm guard.
func (c cidTool) destructiveArguments() (map[string]any, bool) {
	args := c.arguments()
	if c.command == nil {
		_, guarded := c.tool.InputSchema.Properties[confirmArgName]
		return args, guarded
	}
	if rule, _, ok := dynacmd.ConditionalReadOnly(*c.command); ok {
		args[rule.Field] = rule.Values[0]
	}
	args[confirmArgName] = true
	return args, dynacmd.IsDestructiveInvocation(*c.command, args)
}

// cidTools derives, from the built tool list of every server category, the tools that
// declare cid.
func cidTools(t *testing.T, f *clusterArgFixture, m *manifest.Manifest, defaultCID string) []cidTool {
	t.Helper()
	var found []cidTool
	for _, category := range toolCategories {
		for _, tool := range f.server(m, category, defaultCID).buildTools() {
			if _, ok := tool.InputSchema.Properties["cid"]; !ok {
				continue
			}
			entry := cidTool{category: category, tool: tool}
			if staticToolGroup(tool.Name) == nil && tool.Name != "deploy" {
				entry.command = manifestCommandForTool(m, tool.Name)
			}
			found = append(found, entry)
		}
	}
	return found
}

func cidToolNames(tools []cidTool) []string {
	names := make([]string, 0, len(tools))
	for _, tool := range tools {
		names = append(names, tool.name())
	}
	sort.Strings(names)
	return names
}

// invalidCIDs holds every shape of cid that names no cluster.
func invalidCIDs() map[string]any {
	return map[string]any{
		"null":                   nil,
		"empty":                  "",
		"blanks":                 "   ",
		"number":                 7,
		"boolean":                true,
		"list":                   []any{namedCluster},
		"map":                    map[string]any{"id": namedCluster},
		"two ids":                namedCluster + " def456",
		"id and free text":       namedCluster + " and the other one",
		"two display forms":      namedCluster + " (one) def456 (two)",
		"empty display name":     namedCluster + " ()",
		"leading blank":          " " + namedCluster,
		"slash":                  namedCluster + "/def456",
		"longer than any id":     strings.Repeat("a", 65),
		"display form of no id":  "(Cluster)",
		"display form of a path": "../x (Cluster)",
	}
}
