package mcp

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"testing"
)

// Story 640 criterion 10: the built binary, as an MCP client drives it, against a loopback
// fake with a saved default cluster.
func TestBuiltMCPServerRefusesADeleteThatNamesNoCluster(t *testing.T) {
	binPath := buildRunosBinaryForTest(t)

	manifestBody, err := json.Marshal(clusterArgManifest())
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var requests []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requests = append(requests, r.Method+" "+r.URL.Path)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/cli/manifest-version"):
			_, _ = io.WriteString(w, `{"version":"1.0.0"}`)
		case strings.HasSuffix(r.URL.Path, "/cli/manifest"):
			_, _ = w.Write(manifestBody)
		default:
			_, _ = io.WriteString(w, `{}`)
		}
	}))
	t.Cleanup(server.Close)
	home := setupEntryPointConfig(t, server.URL)

	calls := []string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"mcp_bootstrap","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"clusters_delete","arguments":{"cid":"","confirm":true,"deleteBackups":true}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"clusters_delete","arguments":{"confirm":true,"deleteBackups":true}}}`,
	}
	cmd := exec.Command(binPath, "mcp", "serve", "write")
	cmd.Env = buildEntryPointSubprocessEnv(home)
	cmd.Stdin = strings.NewReader(strings.Join(calls, "\n") + "\n")
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("runos mcp serve write: %v\n%s", err, stderr.String())
	}

	answers := map[float64]CallToolResult{}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		var response struct {
			ID     float64        `json:"id"`
			Result CallToolResult `json:"result"`
		}
		if err := json.Unmarshal([]byte(line), &response); err != nil {
			t.Fatalf("line %q: %v", line, err)
		}
		answers[response.ID] = response.Result
	}
	if bootstrap := answers[2]; bootstrap.IsError || len(bootstrap.Content) == 0 {
		t.Fatalf("mcp_bootstrap failed: %+v", bootstrap)
	}
	for id, why := range map[float64]string{3: "because it is an empty string", 4: "because it is absent"} {
		answer := answers[id]
		if !answer.IsError || len(answer.Content) == 0 {
			t.Errorf("call %v = %+v, want a tool error", id, answer)
			continue
		}
		assertToolHolds(t, answer.Content[0].Text, "cid names no cluster, "+why, "The default cluster is cluster1")
	}

	mu.Lock()
	defer mu.Unlock()
	if slices.ContainsFunc(requests, func(r string) bool { return !strings.HasPrefix(r, "GET ") }) {
		t.Errorf("the server sent a request that is not a read: %q", requests)
	}
	t.Logf("requests at the fake: %q", requests)
}
