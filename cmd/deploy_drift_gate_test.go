package cmd

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/runos-official/cli/internal/apps"
	"github.com/runos-official/cli/internal/config"
)

// ---------------------------------------------------------------------------
// preDeployDriftCheck
// ---------------------------------------------------------------------------

// writePulledYaml writes the pulled-app yaml that BuildServerStateForDiff
// would render for raw. The local file matches what the server-state
// renderer produces, so the diff is byte-for-byte clean.
func writePulledYaml(t *testing.T, dir string, raw map[string]any, cid, aid string) string {
	t.Helper()
	state := apps.BuildServerStateForDiff(raw, cid, aid, nil, nil, nil, nil, nil)
	bytes, err := yaml.Marshal(state)
	if err != nil {
		t.Fatalf("marshal yaml: %v", err)
	}
	path := filepath.Join(dir, "runos.yaml")
	if err := os.WriteFile(path, bytes, 0644); err != nil {
		t.Fatalf("write yaml: %v", err)
	}
	return path
}

func TestPreDeployDriftCheck_SkipsWhenYamlMissingIdCidAid(t *testing.T) {
	dir := t.TempDir()
	yamlPath := filepath.Join(dir, "runos.yaml")
	if err := os.WriteFile(yamlPath, []byte("app: hello\nport: 3000\n"), 0644); err != nil {
		t.Fatalf("write: %v", err)
	}

	cfg := &config.Config{AccountID: "acc-1"}
	if err := preDeployDriftCheck(testConfigPhase(cfg, "tok", "k1"), nil, cfg.AccountID, "k1", yamlPath, false, false, false); err != nil {
		t.Errorf("expected nil (gate skipped on fresh deploy yaml), got: %v", err)
	}
}

func TestPreDeployDriftCheck_SkipsWhenYamlUnparseable(t *testing.T) {
	dir := t.TempDir()
	yamlPath := filepath.Join(dir, "runos.yaml")
	// Garbage: not valid yaml. preDeployDriftCheck should fall through silently.
	if err := os.WriteFile(yamlPath, []byte("\t\t::not-yaml::\nkey: [unclosed\n"), 0644); err != nil {
		t.Fatalf("write: %v", err)
	}

	cfg := &config.Config{AccountID: "acc-1"}
	if err := preDeployDriftCheck(testConfigPhase(cfg, "tok", "k1"), nil, cfg.AccountID, "k1", yamlPath, false, false, false); err != nil {
		t.Errorf("expected nil (gate skipped on unparseable yaml), got: %v", err)
	}
}

func TestPreDeployDriftCheck_NoDriftReturnsNil(t *testing.T) {
	dir := t.TempDir()
	raw := map[string]any{
		"id":       "ab12c",
		"name":     "web",
		"replicas": float64(1),
	}
	yamlPath := writePulledYaml(t, dir, raw, "k1", "acc-1")

	srv := fakeConductorForDeploy(t, raw, nil, nil, nil)
	t.Setenv("RUNOS_API_URL", srv.URL)

	cfg := &config.Config{AccountID: "acc-1", ConductorURL: srv.URL}
	if err := preDeployDriftCheck(testConfigPhase(cfg, "tok", "k1"), nil, cfg.AccountID, "k1", yamlPath, false, false, false); err != nil {
		t.Errorf("expected nil for in-sync state, got: %v", err)
	}
}

func TestPreDeployDriftCheck_RefusesOnDrift(t *testing.T) {
	dir := t.TempDir()
	// Local says replicas=1.
	yamlPath := writePulledYaml(t, dir, map[string]any{
		"id":       "ab12c",
		"name":     "web",
		"replicas": float64(1),
	}, "k1", "acc-1")
	// Server says replicas=5, divergent (not just additive).
	srv := fakeConductorForDeploy(t, map[string]any{
		"id":       "ab12c",
		"name":     "web",
		"replicas": float64(5),
	}, nil, nil, nil)
	t.Setenv("RUNOS_API_URL", srv.URL)

	cfg := &config.Config{AccountID: "acc-1", ConductorURL: srv.URL}
	err := preDeployDriftCheck(testConfigPhase(cfg, "tok", "k1"), nil, cfg.AccountID, "k1", yamlPath, false, false, false)
	if err == nil {
		t.Fatal("expected drift refusal")
	}
	if !strings.Contains(err.Error(), "drift") {
		t.Errorf("error should mention drift; got: %v", err)
	}
	if !strings.Contains(err.Error(), "--force") {
		t.Errorf("error should mention --force as the bypass; got: %v", err)
	}
}

// Regression for issue 86: `runos deploy --json` on drift wrote the
// human-readable drift report (boxes, --- local/+++ server, reconcile
// hints) to stdout before the JSON envelope, breaking jq parsers. Under
// --json the refusal output must land on stderr so stdout stays a clean
// JSON stream. Validates by capturing stdout while the gate runs and
// confirming nothing was written to it.
func TestPreDeployDriftCheck_JsonMode_KeepsStdoutClean(t *testing.T) {
	dir := t.TempDir()
	yamlPath := writePulledYaml(t, dir, map[string]any{
		"id":       "ab12c",
		"name":     "web",
		"replicas": float64(1),
	}, "k1", "acc-1")
	srv := fakeConductorForDeploy(t, map[string]any{
		"id":       "ab12c",
		"name":     "web",
		"replicas": float64(5),
	}, nil, nil, nil)
	t.Setenv("RUNOS_API_URL", srv.URL)

	// Redirect os.Stdout to a pipe so we can read what the gate wrote.
	r, w, _ := os.Pipe()
	origStdout := os.Stdout
	os.Stdout = w
	t.Cleanup(func() { os.Stdout = origStdout })

	cfg := &config.Config{AccountID: "acc-1", ConductorURL: srv.URL}
	err := preDeployDriftCheck(testConfigPhase(cfg, "tok", "k1"), nil, cfg.AccountID, "k1", yamlPath, false, false, true /* jsonOutput */)
	w.Close()
	if err == nil {
		t.Fatal("expected drift refusal")
	}

	var buf strings.Builder
	io.Copy(&buf, r)
	if buf.Len() != 0 {
		t.Errorf("--json mode wrote %d bytes to stdout (should be silent):\n%s", buf.Len(), buf.String())
	}
}

func TestPreDeployDriftCheck_LocalSupersetPassesThrough(t *testing.T) {
	// User added new fields locally (the "I edited metricsPort into my
	// yaml and want to deploy" flow). Local is a strict superset of
	// server: nothing on the server gets cleared, deploy just sets
	// the new fields. The gate must allow this without --force.
	dir := t.TempDir()
	yamlPath := writePulledYaml(t, dir, map[string]any{
		"id":       "ab12c",
		"name":     "web",
		"replicas": float64(1),
	}, "k1", "acc-1")

	// Add metricsPort + metricsPath to local — fields the server
	// doesn't have. Local is now a strict superset of server.
	localBytes, err := os.ReadFile(yamlPath)
	if err != nil {
		t.Fatalf("read yaml: %v", err)
	}
	withMetrics := string(localBytes) + "metricsPort: 3000\nmetricsPath: /metrics\n"
	if err := os.WriteFile(yamlPath, []byte(withMetrics), 0644); err != nil {
		t.Fatalf("rewrite yaml: %v", err)
	}

	srv := fakeConductorForDeploy(t, map[string]any{
		"id":       "ab12c",
		"name":     "web",
		"replicas": float64(1),
	}, nil, nil, nil)
	t.Setenv("RUNOS_API_URL", srv.URL)

	cfg := &config.Config{AccountID: "acc-1", ConductorURL: srv.URL}
	if err := preDeployDriftCheck(testConfigPhase(cfg, "tok", "k1"), nil, cfg.AccountID, "k1", yamlPath, false, false, false); err != nil {
		t.Errorf("expected nil (local-superset is the user's intended push), got: %v", err)
	}
}

// I2-4c regression: the warning splits server-only fields by
// clear-on-omit semantics. clusterDomainId is preserve-on-omit, so
// listing it must NOT trigger the "WILL be cleared" copy or the
// "apps pull --force" recovery hint. Both belong to the clear case.
// The field still gets enumerated under the preserve bucket.
func TestPreDeployDriftCheck_ForceServerOnly_PreserveOnly(t *testing.T) {
	dir := t.TempDir()
	yamlPath := writePulledYaml(t, dir, map[string]any{
		"id":       "ab12c",
		"name":     "web",
		"replicas": float64(1),
	}, "k1", "acc-1")
	srv := fakeConductorForDeploy(t, map[string]any{
		"id":              "ab12c",
		"name":            "web",
		"replicas":        float64(1),
		"clusterDomainId": "dom01",
	}, nil, nil, nil)
	t.Setenv("RUNOS_API_URL", srv.URL)

	stderr := captureStderr(t, func() {
		cfg := &config.Config{AccountID: "acc-1", ConductorURL: srv.URL}
		if err := preDeployDriftCheck(testConfigPhase(cfg, "tok", "k1"), nil, cfg.AccountID, "k1", yamlPath, true, false, false); err != nil {
			t.Errorf("expected nil with --force, got: %v", err)
		}
	})

	if !strings.Contains(stderr, "Note: the server has fields your local yaml doesn't") {
		t.Errorf("expected the note header; got:\n%s", stderr)
	}
	if !strings.Contains(stderr, `clusterDomainId ("dom01")`) {
		t.Errorf("expected enumeration of clusterDomainId; got:\n%s", stderr)
	}
	if !strings.Contains(stderr, "Preserved server-side") {
		t.Errorf("expected preserve bucket header; got:\n%s", stderr)
	}
	if strings.Contains(stderr, "WILL be cleared") {
		t.Errorf("preserve-only fields must NOT trigger the cleared-banner; got:\n%s", stderr)
	}
	if strings.Contains(stderr, "runos apps pull") {
		t.Errorf("apps-pull recovery hint should only appear when clear fields are at risk; got:\n%s", stderr)
	}
}

// I2-4c partner: when an actual clear-on-omit field (healthCheckPath)
// drifts server-only, the CLEARED bucket fires AND the apps-pull
// recovery hint shows up. Pre-fix, the same warning text fired
// regardless of which fields were in scope; this test pins both halves.
func TestPreDeployDriftCheck_ForceServerOnly_ClearFieldFires(t *testing.T) {
	dir := t.TempDir()
	yamlPath := writePulledYaml(t, dir, map[string]any{
		"id":       "ab12c",
		"name":     "web",
		"replicas": float64(1),
	}, "k1", "acc-1")
	srv := fakeConductorForDeploy(t, map[string]any{
		"id":              "ab12c",
		"name":            "web",
		"replicas":        float64(1),
		"healthCheckPath": "/healthz",
	}, nil, nil, nil)
	t.Setenv("RUNOS_API_URL", srv.URL)

	stderr := captureStderr(t, func() {
		cfg := &config.Config{AccountID: "acc-1", ConductorURL: srv.URL}
		if err := preDeployDriftCheck(testConfigPhase(cfg, "tok", "k1"), nil, cfg.AccountID, "k1", yamlPath, true, false, false); err != nil {
			t.Errorf("expected nil with --force, got: %v", err)
		}
	})

	if !strings.Contains(stderr, "WILL be cleared") {
		t.Errorf("expected cleared-banner for healthCheckPath; got:\n%s", stderr)
	}
	if !strings.Contains(stderr, `healthCheckPath ("/healthz")`) {
		t.Errorf("expected enumeration of healthCheckPath; got:\n%s", stderr)
	}
	if !strings.Contains(stderr, "runos apps pull") {
		t.Errorf("expected apps-pull recovery hint; got:\n%s", stderr)
	}
}

// captureStderr is the os.Stderr counterpart to captureStdout above.
func captureStderr(t *testing.T, fn func()) string {
	t.Helper()
	old := os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	os.Stderr = w
	done := make(chan string)
	go func() {
		var b strings.Builder
		buf := make([]byte, 4096)
		for {
			n, err := r.Read(buf)
			if n > 0 {
				b.Write(buf[:n])
			}
			if err != nil {
				break
			}
		}
		done <- b.String()
	}()
	fn()
	w.Close()
	os.Stderr = old
	return <-done
}

func TestPreDeployDriftCheck_LegacyEmitsMigrationHint(t *testing.T) {
	dir := t.TempDir()
	// Local says replicas=1 (drift target), divergent vs server.
	yamlPath := writePulledYaml(t, dir, map[string]any{
		"id":       "ab12c",
		"name":     "web",
		"replicas": float64(1),
	}, "k1", "acc-1")
	srv := fakeConductorForDeploy(t, map[string]any{
		"id":       "ab12c",
		"name":     "web",
		"replicas": float64(5),
	}, nil, nil, nil)
	t.Setenv("RUNOS_API_URL", srv.URL)

	// Capture stdout to verify the migration block appears in the
	// refusal output when hasLegacy is true.
	out := captureStdout(t, func() {
		cfg := &config.Config{AccountID: "acc-1", ConductorURL: srv.URL}
		if err := preDeployDriftCheck(testConfigPhase(cfg, "tok", "k1"), nil, cfg.AccountID, "k1", yamlPath, false, true, false); err == nil {
			t.Error("expected gate to refuse on drift, got nil")
		}
	})

	// I2-4d regression: must mention top-level shorthand fields (NOT
	// "deprecated", which contradicted the docs for `domain:`) and the
	// apps-pull migration command.
	if !strings.Contains(out, "top-level shorthand fields") {
		t.Errorf("expected output to mention 'top-level shorthand fields'; got:\n%s", out)
	}
	if strings.Contains(out, "deprecated field names") {
		t.Errorf("output must not call the shorthand 'deprecated' (I2-4d regression); got:\n%s", out)
	}
	if !strings.Contains(out, "runos apps pull") {
		t.Errorf("expected output to recommend 'runos apps pull'; got:\n%s", out)
	}
	if !strings.Contains(out, "RECOMMENDED") {
		t.Errorf("expected output to flag the migration as RECOMMENDED so the LLM picks it; got:\n%s", out)
	}
	// Must NOT lead with --force. The "Deploy anyway" hint should still be
	// present (so power users can bypass) but framed as an "Other options"
	// fallback.
	recommendedIdx := strings.Index(out, "RECOMMENDED")
	deployForceIdx := strings.Index(out, "runos deploy --force")
	if deployForceIdx >= 0 && deployForceIdx < recommendedIdx {
		t.Errorf("--force suggestion should appear AFTER the RECOMMENDED migration block; got:\n%s", out)
	}
}

func TestPreDeployDriftCheck_NonLegacyKeepsStandardOutput(t *testing.T) {
	dir := t.TempDir()
	yamlPath := writePulledYaml(t, dir, map[string]any{
		"id":       "ab12c",
		"name":     "web",
		"replicas": float64(1),
	}, "k1", "acc-1")
	srv := fakeConductorForDeploy(t, map[string]any{
		"id":       "ab12c",
		"name":     "web",
		"replicas": float64(5),
	}, nil, nil, nil)
	t.Setenv("RUNOS_API_URL", srv.URL)

	out := captureStdout(t, func() {
		cfg := &config.Config{AccountID: "acc-1", ConductorURL: srv.URL}
		_ = preDeployDriftCheck(testConfigPhase(cfg, "tok", "k1"), nil, cfg.AccountID, "k1", yamlPath, false, false, false)
	})

	// Standard refusal: no migration messaging.
	if strings.Contains(out, "deprecated field names") || strings.Contains(out, "RECOMMENDED") {
		t.Errorf("standard refusal should not mention deprecated fields or RECOMMENDED; got:\n%s", out)
	}
	if !strings.Contains(out, "Reconcile:") {
		t.Errorf("standard refusal should still suggest Reconcile:; got:\n%s", out)
	}
}

// captureStdout redirects os.Stdout for the duration of fn and returns
// what was written. Used to assert on output that the deploy gate
// prints (rather than putting in the returned error).
func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	os.Stdout = w
	done := make(chan string)
	go func() {
		var b strings.Builder
		buf := make([]byte, 4096)
		for {
			n, err := r.Read(buf)
			if n > 0 {
				b.Write(buf[:n])
			}
			if err != nil {
				break
			}
		}
		done <- b.String()
	}()
	fn()
	w.Close()
	os.Stdout = old
	return <-done
}

func TestPreDeployDriftCheck_ForceBypassesGate(t *testing.T) {
	dir := t.TempDir()
	yamlPath := writePulledYaml(t, dir, map[string]any{
		"id":       "ab12c",
		"name":     "web",
		"replicas": float64(1),
	}, "k1", "acc-1")
	srv := fakeConductorForDeploy(t, map[string]any{
		"id":       "ab12c",
		"name":     "web",
		"replicas": float64(5),
	}, nil, nil, nil)
	t.Setenv("RUNOS_API_URL", srv.URL)

	cfg := &config.Config{AccountID: "acc-1", ConductorURL: srv.URL}
	if err := preDeployDriftCheck(testConfigPhase(cfg, "tok", "k1"), nil, cfg.AccountID, "k1", yamlPath, true, false, false); err != nil {
		t.Errorf("expected nil with --force despite drift; got: %v", err)
	}
}

func TestPreDeployDriftCheck_FetchFailureWarnsButProceeds(t *testing.T) {
	// Server returns 500 on every endpoint, simulates a transient API issue.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(500)
	}))
	defer srv.Close()
	t.Setenv("RUNOS_API_URL", srv.URL)

	dir := t.TempDir()
	yamlPath := writePulledYaml(t, dir, map[string]any{
		"id":       "ab12c",
		"name":     "web",
		"replicas": float64(1),
	}, "k1", "acc-1")

	cfg := &config.Config{AccountID: "acc-1", ConductorURL: srv.URL}
	// Even though fetch fails, the gate should not block, the deploy
	// will fail loudly later if the API is genuinely unreachable.
	if err := preDeployDriftCheck(testConfigPhase(cfg, "tok", "k1"), nil, cfg.AccountID, "k1", yamlPath, false, false, false); err != nil {
		t.Errorf("expected nil (warn-and-proceed on fetch failure), got: %v", err)
	}
}
