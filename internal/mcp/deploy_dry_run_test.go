package mcp

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/runos-official/cli/internal/manifest"
)

// The deploy tool offers dry_run as a boolean (criterion 6).
func TestDeployToolSchemaHasDryRun(t *testing.T) {
	srv := &Server{
		manifest: &manifest.Manifest{Commands: []manifest.Command{{Command: "deploy", MCP: []string{"sensitive_write"}}}},
		version:  "test",
		category: "sensitive_write",
	}
	tool := mustFindTool(t, srv.buildTools(), "deploy")
	prop, ok := tool.InputSchema.Properties["dry_run"]
	if !ok {
		t.Fatal("the deploy tool has no dry_run property")
	}
	if prop.Type != "boolean" {
		t.Errorf("dry_run type = %q, want boolean", prop.Type)
	}
	if !strings.Contains(tool.Description, "dry_run") || !strings.Contains(prop.Description, "VCS") {
		t.Errorf("the deploy tool does not explain dry_run and its VCS limit:\n%s\n%s", tool.Description, prop.Description)
	}
}

func TestBuildDeployArgs_DryRun(t *testing.T) {
	got := buildDeployArgs(map[string]any{"dry_run": true, "cid": "k1", "yaml_file": "runos.yaml", "force": true})
	for _, want := range []string{"--dry-run", "--json", "--cid", "--config", "--force"} {
		if !contains(got, want) {
			t.Errorf("argv lacks %s: %v", want, got)
		}
	}
	if contains(got, "--follow") {
		t.Errorf("a dry run must not follow: %v", got)
	}

	real := buildDeployArgs(map[string]any{"dry_run": false})
	if contains(real, "--dry-run") || !contains(real, "--follow") {
		t.Errorf("dry_run false changed the real deploy argv: %v", real)
	}
}

// dryRunRecorder is a Conductor for the real runos binary: the manifest
// bootstrap, the app's deploy-state, a refused secret value read, and
// the app's preparation route, which answers a decide-only body with
// the contract C refusal fixture.
type dryRunRecorder struct {
	t            *testing.T
	capabilities string // raw JSON; "" leaves the member out
	stateStatus  int

	mu       sync.Mutex
	paths    []string
	prepares []string
}

func (d *dryRunRecorder) serve() *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		d.mu.Lock()
		d.paths = append(d.paths, r.Method+" "+r.URL.Path)
		d.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		p := r.URL.Path
		switch {
		case strings.HasSuffix(p, "/cli/manifest-version"):
			w.Write([]byte(`{"version":"1.0.0"}`))
		case strings.HasSuffix(p, "/cli/manifest"):
			w.Write([]byte(`{"version":"1.0.0","commands":[]}`))
		case strings.HasSuffix(p, "/apps/ab123/deploy-state"):
			if d.stateStatus != 0 {
				w.WriteHeader(d.stateStatus)
				w.Write([]byte(`{"error":"not found"}`))
				return
			}
			caps := ""
			if d.capabilities != "" {
				caps = `,"capabilities":` + d.capabilities
			}
			w.Write([]byte(`{"app":{"id":"ab123","name":"demo","deployType":"cli","replicas":1},"envVars":{},` +
				`"secretEnvKeys":{"keys":[],"platformInjectedKeys":[]},"secretFiles":[],"overrides":[],"requires":{},` +
				`"dependencies":[],"cliArchives":{"archives":[]},"networkAccess":[],"domains":[]` + caps + `}`))
		case strings.HasSuffix(p, "/prepare-cli-deployment"):
			d.mu.Lock()
			d.prepares = append(d.prepares, string(body))
			d.mu.Unlock()
			if strings.Contains(string(body), `"decideOnly":true`) {
				b, err := os.ReadFile(filepath.Join("..", "deploy", "testdata", "contract_c", "decide_refuse.json"))
				if err != nil {
					d.t.Errorf("read fixture: %v", err)
				}
				w.Write(b)
				return
			}
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte(`{"error":"a real preparation reached the recorder"}`))
		default:
			w.WriteHeader(http.StatusForbidden)
			w.Write([]byte(`{"error":"refused by the recorder"}`))
		}
	}))
	d.t.Cleanup(srv.Close)
	return srv
}

// TestDeployToolDryRunEndToEnd runs the MCP deploy tool with dry_run
// through the real runos binary (criterion 6, and the MCP half of the
// capability ruling on question 453).
func TestDeployToolDryRunEndToEnd(t *testing.T) {
	binPath := buildRunosBinaryForTest(t)

	setup := func(t *testing.T, d *dryRunRecorder) map[string]any {
		srv := d.serve()
		home := t.TempDir()
		if err := os.MkdirAll(filepath.Join(home, ".runos"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(home, ".runos", "config.json"), []byte(`{"account_id":"acc1"}`), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("HOME", home)
		t.Setenv("RUNOS_API_KEY", "test-key")
		t.Setenv("RUNOS_ACCOUNT_ID", "acc1")
		t.Setenv("RUNOS_API_URL", srv.URL)
		t.Setenv("RUNOS_CLUSTER_ID", "")
		os.Unsetenv("RUNOS_CLUSTER_ID")
		t.Setenv("RUNOS_SCOPED", "")
		os.Unsetenv("RUNOS_SCOPED")

		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "Dockerfile"), []byte("FROM scratch\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		yamlPath := filepath.Join(dir, "runos.yaml")
		yaml := "app: demo\nid: ab123\ncid: k1\naid: acc1\ndeployType: cli\nport: 3000\n"
		if err := os.WriteFile(yamlPath, []byte(yaml), 0o644); err != nil {
			t.Fatal(err)
		}
		return map[string]any{"dry_run": true, "cid": "k1", "yaml_file": yamlPath, "force": true}
	}

	t.Run("decideOnly true returns the decision and the list", func(t *testing.T) {
		d := &dryRunRecorder{t: t, capabilities: `{"decideOnly":true,"envPreserved":false}`}
		out, _, err := runDeployTool(binPath, setup(t, d))
		if err != nil {
			t.Fatalf("the dry run returned an error: %v", err)
		}
		if len(d.prepares) != 1 {
			t.Fatalf("preparation requests = %d, want 1: %v", len(d.prepares), d.paths)
		}
		var sent map[string]any
		if err := json.Unmarshal([]byte(d.prepares[0]), &sent); err != nil || sent["decideOnly"] != true {
			t.Errorf("the preparation body is not a decide-only request: %s", d.prepares[0])
		}
		for _, p := range d.paths {
			if strings.Contains(p, "/upload") || strings.HasPrefix(p, "GET /jobs/") {
				t.Errorf("the dry run went on to %s", p)
			}
		}
		for _, want := range []string{`"decision": "refuse"`, "apps.services.link", "apps.services.create"} {
			if !strings.Contains(out, want) {
				t.Errorf("the tool output lacks %q:\n%s", want, out)
			}
		}
	})

	for _, row := range []struct {
		name         string
		capabilities string
		stateStatus  int
	}{
		{"decideOnly false", `{"decideOnly":false,"envPreserved":false}`, 0},
		{"capabilities absent", "", 0},
		{"deploy-state 404", "", http.StatusNotFound},
	} {
		t.Run(row.name+" refuses before the preparation", func(t *testing.T) {
			d := &dryRunRecorder{t: t, capabilities: row.capabilities, stateStatus: row.stateStatus}
			_, _, err := runDeployTool(binPath, setup(t, d))
			if err == nil || !strings.Contains(err.Error(), "does not support a dry run") {
				t.Errorf("err = %v, want the unsupported-server refusal", err)
			}
			if len(d.prepares) != 0 {
				t.Errorf("the preparation route received %d requests", len(d.prepares))
			}
		})
	}
}
