package mcp

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/manifest"
)

// gateWarningPrefix starts every warning the bootstrap gate prepends.
const gateWarningPrefix = "[runos-mcp warning]"

// signInAdvice is the end of today's warning for an expired sign-in or an
// unreachable API (story 542 criterion 3 pins it unchanged).
const signInAdvice = "Fix that (an expired sign-in needs `runos login`), then call mcp_bootstrap again.\n\n"

// forbiddenBodies are the 403 bodies the 403 tests run against. The second
// one carries server advice that the 403 warning must not repeat (finding
// 1944): whatever Conductor writes, the warning text is the CLI's own.
var forbiddenBodies = []struct {
	name string
	body string
}{
	{"plain refusal", ""},
	{"refusal with sign-in advice", `{"error":"Forbidden","code":"authz.denied","recovery":["Run runos login and call mcp_bootstrap again."]}`},
}

// bootstrapConductor is a fake Conductor for story 542. The MCP executor
// asks it for mcp_bootstrap, which answers bootstrapStatus with
// bootstrapBody (a generic refusal when empty). The real runos binary asks
// it for the manifest, the app's deploy-state, a decide-only preparation
// and a job's progress, which all succeed.
func bootstrapConductor(t *testing.T, bootstrapStatus int, bootstrapBody string) *httptest.Server {
	t.Helper()
	fixture, err := os.ReadFile(filepath.Join("..", "deploy", "testdata", "contract_c", "decide_refuse.json"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	if bootstrapBody == "" {
		bootstrapBody = `{"error":"bootstrap answered ` + http.StatusText(bootstrapStatus) + `","code":"fake.refusal"}`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		p := r.URL.Path
		switch {
		case p == "/mcp/bootstrap":
			w.WriteHeader(bootstrapStatus)
			_, _ = w.Write([]byte(bootstrapBody))
		case p == "/clusters":
			_, _ = w.Write([]byte(`{"clusters":["c1"]}`))
		case strings.HasSuffix(p, "/cli/manifest-version"):
			_, _ = w.Write([]byte(`{"version":"1.0.0"}`))
		case strings.HasSuffix(p, "/cli/manifest"):
			_, _ = w.Write([]byte(`{"version":"1.0.0","commands":[]}`))
		case strings.HasSuffix(p, "/apps/ab123/deploy-state"):
			_, _ = w.Write([]byte(`{"app":{"id":"ab123","name":"demo","deployType":"cli","replicas":1},"envVars":{},` +
				`"secretEnvKeys":{"keys":[],"platformInjectedKeys":[]},"secretFiles":[],"overrides":[],"requires":{},` +
				`"dependencies":[],"cliArchives":{"archives":[]},"networkAccess":[],"domains":[],` +
				`"capabilities":{"decideOnly":true,"envPreserved":false}}`))
		case strings.HasSuffix(p, "/prepare-cli-deployment"):
			_, _ = w.Write(fixture)
		case p == "/jobs/"+parityJobID+"/deployment-progress":
			_, _ = w.Write([]byte(`{"version":"runos.deployment-progress.v1","jobId":"` + parityJobID +
				`","appId":"ab123","state":"completed","stages":[]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// bootstrapRefusalEnv points the MCP executor and every runos subprocess at
// apiURL with an API key, the way a CI runner holding a deploy key runs.
func bootstrapRefusalEnv(t *testing.T, apiURL string) {
	t.Helper()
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
	t.Setenv("RUNOS_API_URL", apiURL)
	for _, name := range []string{"RUNOS_CLUSTER_ID", "RUNOS_SCOPED"} {
		t.Setenv(name, "")
		os.Unsetenv(name)
	}
}

// newBootstrapRefusalServer is an MCP server of category whose tool calls
// go through the real executor to apiURL.
func newBootstrapRefusalServer(category, apiURL string) *Server {
	m := &manifest.Manifest{Commands: []manifest.Command{
		{Command: "mcp/bootstrap", Method: "GET", Endpoint: "/mcp/bootstrap"},
		{Command: "mcp/topics/search"},
		{Command: "mcp/topics/show"},
		{Command: "clusters/list", Method: "GET", Endpoint: "/clusters", MCP: []string{category}},
		{Command: "deploy", MCP: []string{"sensitive_write"}},
	}}
	return &Server{manifest: m, executor: NewCommandExecutor(m, apiURL), version: "test", category: category}
}

// useRunosBinary makes the subprocess tools run binPath for this test.
func useRunosBinary(t *testing.T, binPath string) {
	t.Helper()
	previous := runosExecutable
	runosExecutable = func() (string, error) { return binPath, nil }
	t.Cleanup(func() { runosExecutable = previous })
}

// callTool sends one tools/call with args to srv and returns its result.
func callTool(t *testing.T, srv *Server, name string, args map[string]any) CallToolResult {
	t.Helper()
	params, err := json.Marshal(CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	req := &Request{JSONRPC: "2.0", ID: 1, Method: "tools/call", Params: params}
	return toolCallResult(t, srv.handleToolsCall(req))
}

// dryRunDeployArgs writes a checkout of app ab123 and returns the deploy
// tool arguments for a dry run of it.
func dryRunDeployArgs(t *testing.T) map[string]any {
	t.Helper()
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

// assertOneWarningInFront checks that text starts with exactly one gate
// warning and returns that warning.
func assertOneWarningInFront(t *testing.T, text string) string {
	t.Helper()
	if !strings.HasPrefix(text, gateWarningPrefix) {
		t.Fatalf("the result does not start with the gate warning:\n%s", text)
	}
	if n := strings.Count(text, gateWarningPrefix); n != 1 {
		t.Errorf("the result carries %d gate warnings, want 1:\n%s", n, text)
	}
	warning, _, _ := strings.Cut(text, "\n\n")
	return warning
}

// assertForbiddenWarning is story 542 criterion 2: the warning names the
// authorisation refusal and says the call ran without the instructions,
// and it sends the caller neither to `runos login` nor back to bootstrap.
func assertForbiddenWarning(t *testing.T, warning string) {
	t.Helper()
	for _, want := range []string{"not authorised to read the RunOS MCP instructions", "ran without them", "administrator"} {
		if !strings.Contains(warning, want) {
			t.Errorf("the 403 warning lacks %q:\n%s", want, warning)
		}
	}
	for _, banned := range []string{"runos login", "call mcp_bootstrap again"} {
		if strings.Contains(warning, banned) {
			t.Errorf("the 403 warning contains %q:\n%s", banned, warning)
		}
	}
}

// Story 542 criteria 1 and 2. A deploy key whose bootstrap answers 403 can
// never open the gate. Deploy (dry run) and jobs_follow on the
// sensitive-write server still return their real result, behind one
// warning that tells the truth about the 403.
func TestBootstrapForbidden_DeployAndFollowRunWithOneTruthfulWarning(t *testing.T) {
	useRunosBinary(t, buildRunosBinaryForTest(t))
	for _, refusal := range forbiddenBodies {
		t.Run(refusal.name, func(t *testing.T) {
			deployAndFollowAfterForbiddenBootstrap(t, refusal.body)
		})
	}
}

func deployAndFollowAfterForbiddenBootstrap(t *testing.T, body string) {
	api := bootstrapConductor(t, http.StatusForbidden, body)
	bootstrapRefusalEnv(t, api.URL)
	srv := newBootstrapRefusalServer("sensitive_write", api.URL)

	// The bootstrap call itself keeps Conductor's whole refusal: that is
	// where the caller reads what the server said.
	bootstrap := callTool(t, srv, "mcp_bootstrap", nil)
	if !bootstrap.IsError || !strings.Contains(bootstrap.Content[0].Text, `"statusCode": 403`) {
		t.Fatalf("the bootstrap must fail with the 403 envelope, got: %+v", bootstrap)
	}
	if body != "" && !strings.Contains(bootstrap.Content[0].Text, "Run runos login and call mcp_bootstrap again.") {
		t.Errorf("the bootstrap error lost the server's own fields:\n%s", bootstrap.Content[0].Text)
	}

	deploy := callTool(t, srv, "deploy", dryRunDeployArgs(t))
	if deploy.IsError {
		t.Fatalf("deploy dry_run returned an error: %s", deploy.Content[0].Text)
	}
	assertForbiddenWarning(t, assertOneWarningInFront(t, deploy.Content[0].Text))
	for _, want := range []string{`"decision": "refuse"`, "apps.services.link"} {
		if !strings.Contains(deploy.Content[0].Text, want) {
			t.Errorf("the deploy result lacks the decision %q:\n%s", want, deploy.Content[0].Text)
		}
	}

	follow := callTool(t, srv, "jobs_follow", map[string]any{"job_id": parityJobID})
	if follow.IsError {
		t.Fatalf("jobs_follow returned an error: %s", follow.Content[0].Text)
	}
	assertForbiddenWarning(t, assertOneWarningInFront(t, follow.Content[0].Text))
	if !strings.Contains(strings.ToLower(follow.Content[0].Text), "completed") {
		t.Errorf("jobs_follow did not reach the terminal state:\n%s", follow.Content[0].Text)
	}
}

// Story 542 criterion 5. The 403 rule is the same on every server that
// carries the bootstrap gate: a manifest tool and jobs_follow both run with
// the 403 warning.
func TestBootstrapForbidden_SameRuleOnEveryGatedServer(t *testing.T) {
	useRunosBinary(t, buildRunosBinaryForTest(t))
	for _, category := range []string{"read", "write", "sensitive_write"} {
		for _, refusal := range forbiddenBodies {
			t.Run(category+"/"+refusal.name, func(t *testing.T) {
				forbiddenRuleOnServer(t, category, refusal.body)
			})
		}
	}
}

func forbiddenRuleOnServer(t *testing.T, category, body string) {
	api := bootstrapConductor(t, http.StatusForbidden, body)
	bootstrapRefusalEnv(t, api.URL)
	srv := newBootstrapRefusalServer(category, api.URL)

	if bootstrap := callTool(t, srv, "mcp_bootstrap", nil); !bootstrap.IsError {
		t.Fatal("expected the bootstrap to fail")
	}
	for _, call := range []struct {
		tool string
		args map[string]any
		want string
	}{
		{"clusters_list", nil, "c1"},
		{"jobs_follow", map[string]any{"job_id": parityJobID}, "completed"},
	} {
		result := callTool(t, srv, call.tool, call.args)
		if result.IsError {
			t.Fatalf("%s returned an error: %s", call.tool, result.Content[0].Text)
		}
		assertForbiddenWarning(t, assertOneWarningInFront(t, result.Content[0].Text))
		if !strings.Contains(strings.ToLower(result.Content[0].Text), call.want) {
			t.Errorf("%s lacks its real result %q:\n%s", call.tool, call.want, result.Content[0].Text)
		}
	}
}

// Story 542 criterion 3. An expired sign-in (401), a server fault (5xx)
// and an unreachable API keep today's warning, which sends the caller to
// `runos login` and back to mcp_bootstrap.
func TestBootstrapFailure_NonForbiddenKeepsTodaysWarning(t *testing.T) {
	for _, row := range []struct {
		name   string
		status int // 0: the API is unreachable
	}{
		{"401 expired sign-in", http.StatusUnauthorized},
		{"500 server fault", http.StatusInternalServerError},
		{"503 server fault", http.StatusServiceUnavailable},
		{"transport failure", 0},
	} {
		t.Run(row.name, func(t *testing.T) {
			api := bootstrapConductor(t, row.status, "")
			apiURL := api.URL
			if row.status == 0 {
				api.Close()
			}
			bootstrapRefusalEnv(t, apiURL)
			srv := newBootstrapRefusalServer("write", apiURL)

			if bootstrap := callTool(t, srv, "mcp_bootstrap", nil); !bootstrap.IsError {
				t.Fatal("expected the bootstrap to fail")
			}
			// manifest_update is gate-exempt and carries no warning, so a
			// gated manifest tool shows the warning. The unreachable API
			// refuses that tool too; the warning still leads its error.
			result := callTool(t, srv, "clusters_list", nil)
			text := result.Content[0].Text
			assertOneWarningInFront(t, text)
			if !strings.HasPrefix(text, "[runos-mcp warning] mcp_bootstrap failed on this server, so its instructions were never read and this call ran without them. The bootstrap error was: ") {
				t.Errorf("the warning does not open with today's text:\n%s", text)
			}
			if !strings.Contains(text, signInAdvice) {
				t.Errorf("the warning lacks today's advice %q:\n%s", signInAdvice, text)
			}
			if strings.Contains(text, "not authorised") {
				t.Errorf("a non-403 failure got the authorisation warning:\n%s", text)
			}
		})
	}
}

// Story 542 criterion 4. A caller that never attempted mcp_bootstrap is
// still refused on deploy with today's mandatory-bootstrap text, and no
// deploy subprocess starts.
func TestBootstrapGate_RefusesDeployWhenNoAttemptWasMade(t *testing.T) {
	previous := runosExecutable
	runosExecutable = func() (string, error) {
		t.Error("the gate let deploy start a subprocess before any bootstrap attempt")
		return "", os.ErrNotExist
	}
	t.Cleanup(func() { runosExecutable = previous })
	srv := newBootstrapRefusalServer("sensitive_write", "http://192.0.2.1")

	result := callTool(t, srv, "deploy", map[string]any{"dry_run": true})

	if !result.IsError {
		t.Fatal("expected the bootstrap gate to refuse deploy")
	}
	want := "ERROR: You must call the mcp_bootstrap tool before using any other tools. Call mcp_bootstrap now (no arguments needed) to receive critical instructions for correct RunOS usage."
	if result.Content[0].Text != want {
		t.Errorf("refusal text changed:\n got: %s\nwant: %s", result.Content[0].Text, want)
	}
}
