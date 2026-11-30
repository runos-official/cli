package mcp

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// parityJobID is the job the parity server's preparation names; it has
// the UUID shape runos follow requires.
const parityJobID = "66666666-6666-4666-8666-666666666666"

// startParityServer serves one deploy of app01 on cluster1 and its job:
// the manifest bootstrap, deploy-state, the secret value read, the app's
// own preparation, the upload, and a completed progress read. Every
// other path answers 404. It records "METHOD path" for every request
// that is not the manifest bootstrap.
func startParityServer(t *testing.T) (*httptest.Server, func() []string, func()) {
	t.Helper()
	var mu sync.Mutex
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/cli/manifest-version"):
			_, _ = w.Write([]byte(`{"version":"1.0.0"}`))
			return
		case strings.HasSuffix(r.URL.Path, "/cli/manifest"):
			_, _ = w.Write([]byte(`{"version":"1.0.0","commands":[]}`))
			return
		}
		mu.Lock()
		seen = append(seen, r.Method+" "+r.URL.Path)
		mu.Unlock()
		switch r.Method + " " + r.URL.Path {
		case "GET /acct1/cluster1/apps/app01/deploy-state":
			_, _ = w.Write([]byte(`{"app":{"id":"app01","name":"demo","deployType":"cli"},"envVars":{},` +
				`"secretEnvKeys":{"keys":[],"platformInjectedKeys":[]},"secretFiles":[],"overrides":[],"requires":{},` +
				`"dependencies":[],"cliArchives":{"archives":[]},"networkAccess":[],"domains":[],` +
				`"capabilities":{"decideOnly":false,"envPreserved":false}}`))
		case "GET /acct1/cluster1/apps/app01/secret-env-vars":
			_, _ = w.Write([]byte(`{"envVars":{}}`))
		case "POST /acct1/cluster1/apps/app01/prepare-cli-deployment":
			_, _ = w.Write([]byte(`{"jobId":"` + parityJobID + `","appId":"app01","uploadUrl":"/upload","token":"upload-tok","expiresAt":"2099-01-01T00:00:00Z"}`))
		case "POST /upload":
			w.WriteHeader(http.StatusOK)
		case "GET /jobs/" + parityJobID + "/deployment-progress":
			_, _ = w.Write([]byte(`{"version":"runos.deployment-progress.v1","jobId":"` + parityJobID + `","appId":"app01","state":"completed","stages":[]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	read := func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), seen...)
	}
	reset := func() {
		mu.Lock()
		defer mu.Unlock()
		seen = nil
	}
	return srv, read, reset
}

// TestMCPDeployAndJobsFollow_MatchNativeRoutes is story 491 test 6
// (criterion 7): the MCP deploy and jobs_follow tools need no new
// argument. Their argv carries no mode argument, and the real runos
// binary run with it reaches exactly the routes the native commands
// reach, with RUNOS_SCOPED unset or set in the MCP server's environment,
// and with the native commands given the retired --scoped flag.
func TestMCPDeployAndJobsFollow_MatchNativeRoutes(t *testing.T) {
	binPath := buildRunosBinaryForTest(t)
	srv, requests, reset := startParityServer(t)
	home := setupEntryPointConfig(t, srv.URL)

	// Every run starts from the same checkout: a deploy writes ids and
	// sidecars into its directory, which would change the next run.
	dir := t.TempDir()
	yamlPath := filepath.Join(dir, "runos.yaml")
	resetCheckout := func(t *testing.T) {
		t.Helper()
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(filepath.Join(dir, "Dockerfile"), []byte("FROM scratch\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(yamlPath, []byte("app: demo\nid: app01\ndeployType: cli\nport: 3000\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	mcpDeploy := buildDeployArgs(map[string]any{"cid": "cluster1", "yaml_file": yamlPath})
	mcpFollow := jobsFollowArgs(parityJobID)
	for _, argv := range [][]string{mcpDeploy, mcpFollow} {
		for _, a := range argv {
			if strings.Contains(strings.ToLower(a), "scoped") {
				t.Fatalf("an MCP tool argv carries a mode argument: %v", argv)
			}
		}
	}

	run := func(t *testing.T, argv []string, retiredEnv bool) []string {
		t.Helper()
		reset()
		resetCheckout(t)
		cmd := exec.Command(binPath, argv...)
		cmd.Dir = dir
		cmd.Env = buildEntryPointSubprocessEnv(home)
		cmd.Env = append(cmd.Env, "RUNOS_SCOPED=")
		if retiredEnv {
			cmd.Env = append(cmd.Env, "RUNOS_SCOPED=1")
		}
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("runos %v: %v\n%s", argv, err, out)
		}
		return requests()
	}

	cases := []struct {
		name   string
		mcp    []string
		native [][]string
	}{
		{"deploy", mcpDeploy, [][]string{
			{"deploy", "--follow", "--cid", "cluster1", "--config", yamlPath},
			{"deploy", "--follow", "--cid", "cluster1", "--config", yamlPath, "--scoped"},
		}},
		{"jobs_follow", mcpFollow, [][]string{
			{"jobs", "follow", parityJobID},
			{"follow", parityJobID, "--scoped"},
			{"jobs", "follow", parityJobID, "--scoped"},
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			want := run(t, tc.mcp, false)
			if len(want) == 0 {
				t.Fatal("the MCP argv reached no route")
			}
			check := func(label string, got []string) {
				if strings.Join(got, "\n") != strings.Join(want, "\n") {
					t.Errorf("%s routes differ from the MCP tool's\n--- %s ---\n%s\n--- MCP ---\n%s",
						label, label, strings.Join(got, "\n"), strings.Join(want, "\n"))
				}
			}
			check("MCP with RUNOS_SCOPED=1", run(t, tc.mcp, true))
			for _, argv := range tc.native {
				check(strings.Join(argv, " "), run(t, argv, false))
			}
		})
	}
}
