package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/apps"
	"github.com/runos-official/cli/internal/deploy"
	"github.com/runos-official/cli/internal/dynacmd"
)

// fakeConductorForDeploy answers the endpoints BuildDiffReport / syncAppState
// hit. The `env` arg seeds BOTH /secret-env-vars (Secret) and /env-vars
// (ConfigMap) responses for callers that don't care about the split; tests
// that need to differentiate can use fakeConductorForDeploySplit below.
func fakeConductorForDeploy(t *testing.T, raw map[string]any, env map[string]string, secrets []apps.SecretFileSummary, overrides []apps.OverrideSummary) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if olderServerDeployState(w, r) {
			return
		}
		w.Header().Set("Content-Type", "application/json")
		var body any
		switch {
		case strings.HasSuffix(r.URL.Path, "/secret-env-vars"):
			if env == nil {
				env = map[string]string{}
			}
			body = env
		case strings.HasSuffix(r.URL.Path, "/env-vars"):
			// Plain env vars (ConfigMap). Empty by default — tests that
			// need both sides populated should use the split helper.
			body = map[string]string{}
		case strings.HasSuffix(r.URL.Path, "/secret-files"):
			if secrets == nil {
				secrets = []apps.SecretFileSummary{}
			}
			body = map[string]any{"files": secrets}
		case strings.HasSuffix(r.URL.Path, "/overrides"):
			if overrides == nil {
				overrides = []apps.OverrideSummary{}
			}
			body = overrides
		case strings.HasSuffix(r.URL.Path, "/requires"):
			body = map[string]apps.ServiceRequirement{}
		case strings.HasSuffix(r.URL.Path, "/dependencies"):
			// deploy.GetAppDependencies (used by syncAppState) is unchanged.
			body = []deploy.AppDependency{}
		default:
			body = raw
		}
		w.WriteHeader(http.StatusOK)
		if err := json.NewEncoder(w).Encode(body); err != nil {
			t.Fatalf("encode response: %v", err)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// ---------------------------------------------------------------------------
// syncAppState — localMissingServerHas tracking
// ---------------------------------------------------------------------------

// TestAutoDetectDeployYAML pins the I15-A fix: a multi-yaml directory
// now surfaces the candidate list mirroring `apps diff`'s auto-detect
// instead of the legacy "runos.yaml not found at <path>" dead-end.
// Single-candidate dirs auto-pick (valid OR partial), and empty dirs
// return `("", nil)` so the caller falls back to LoadConfig's own
// not-found message.
func TestAutoDetectDeployYAML(t *testing.T) {
	writeYAML := func(t *testing.T, dir, name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	pulledYAML := func(app, id, cid, aid string) string {
		return fmt.Sprintf("app: %q\nid: %q\ncid: %q\naid: %q\n", app, id, cid, aid)
	}
	freshYAML := func(app string) string {
		return fmt.Sprintf("app: %q\n", app)
	}

	t.Run("empty dir returns empty + nil error (caller falls back)", func(t *testing.T) {
		dir := t.TempDir()
		got, err := autoDetectDeployYAML(dir)
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		if got != "" {
			t.Errorf("got %q, want empty", got)
		}
	})

	t.Run("single valid yaml is auto-picked", func(t *testing.T) {
		dir := t.TempDir()
		writeYAML(t, dir, "runos.c1.a1.yaml", pulledYAML("app1", "a1", "c1", "acc1"))
		got, err := autoDetectDeployYAML(dir)
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		if filepath.Base(got) != "runos.c1.a1.yaml" {
			t.Errorf("got %q, want runos.c1.a1.yaml", got)
		}
	})

	t.Run("single partial (fresh) yaml is auto-picked too", func(t *testing.T) {
		dir := t.TempDir()
		writeYAML(t, dir, "runos.yaml", freshYAML("myapp"))
		got, err := autoDetectDeployYAML(dir)
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		if filepath.Base(got) != "runos.yaml" {
			t.Errorf("got %q, want runos.yaml", got)
		}
	})

	t.Run("two pulled yamls surface candidate list", func(t *testing.T) {
		dir := t.TempDir()
		writeYAML(t, dir, "runos.c1.a1.yaml", pulledYAML("app1", "a1", "c1", "acc1"))
		writeYAML(t, dir, "runos.c2.a2.yaml", pulledYAML("app2", "a2", "c2", "acc1"))
		_, err := autoDetectDeployYAML(dir)
		if err == nil {
			t.Fatal("expected multi-candidate error, got nil")
		}
		msg := err.Error()
		if !strings.Contains(msg, "multiple runos yaml candidates") {
			t.Errorf("error %q missing multi-candidate phrase", msg)
		}
		if !strings.Contains(msg, "runos.c1.a1.yaml") || !strings.Contains(msg, "runos.c2.a2.yaml") {
			t.Errorf("error %q missing candidate filenames", msg)
		}
		if !strings.Contains(msg, "-c <path>") {
			t.Errorf("error %q missing actionable `-c <path>` hint", msg)
		}
	})

	t.Run("valid + partial mix also surfaces candidate list", func(t *testing.T) {
		dir := t.TempDir()
		writeYAML(t, dir, "runos.c1.a1.yaml", pulledYAML("app1", "a1", "c1", "acc1"))
		writeYAML(t, dir, "runos.yaml", freshYAML("fresh"))
		_, err := autoDetectDeployYAML(dir)
		if err == nil {
			t.Fatal("expected multi-candidate error, got nil")
		}
		if !strings.Contains(err.Error(), "multiple runos yaml candidates") {
			t.Errorf("error %q missing multi-candidate phrase", err.Error())
		}
	})
}

func TestSyncAppState_LocalMissingServerHas_FlagsKeysServerHasButLocalDoesNot(t *testing.T) {
	// Reproduces the user-deletes-key-from-.env, deploy-silently-re-adds
	// scenario. The server has DATABASE_URL + APP_NAME; the local .env
	// has only APP_NAME (user deleted DATABASE_URL). syncAppState must
	// surface DATABASE_URL on the result so runDeploy can warn that
	// the deletion didn't propagate.
	dir := t.TempDir()
	envPath := filepath.Join(dir, ".smoke.env")
	if err := os.WriteFile(envPath, []byte("APP_NAME=smoke\n"), 0o600); err != nil {
		t.Fatalf("write env: %v", err)
	}
	yamlPath := filepath.Join(dir, "runos.yaml")
	if err := os.WriteFile(yamlPath, []byte("app: smoke\n"), 0o644); err != nil {
		t.Fatalf("write yaml: %v", err)
	}

	srv := fakeConductorForDeploy(t, nil, map[string]string{
		"APP_NAME":     "smoke",
		"DATABASE_URL": "postgresql://server/has/this",
		"FEATURE_FLAG": "true",
	}, nil, nil)
	svc := deploy.NewService(srv.URL, "tok", "mycluster3", "myacct")

	cfg := &deploy.DeployConfig{
		ID:        "app03",
		App:       "smoke",
		SecretEnv: ".smoke.env",
	}
	res, err := syncAppState(diskFiles(), testStatePhase(svc, srv.URL), cfg, yamlPath, "mycluster3", keepYAMLIDs)
	if err != nil {
		t.Fatalf("syncAppState: %v", err)
	}
	want := []string{"DATABASE_URL", "FEATURE_FLAG"}
	if got := res.secretLocalMissingServerHas; !equalStrings(got, want) {
		t.Errorf("secretLocalMissingServerHas = %v, want %v", got, want)
	}
}

func TestSyncAppState_LocalMissingServerHas_EmptyWhenLocalEnvFileAbsent(t *testing.T) {
	// First-time materialisation (no .env on disk yet): every server key
	// IS technically "local-missing", but it's a fresh pull, not a
	// reverted deletion. The warning would be misleading; the field
	// must stay empty.
	dir := t.TempDir()
	yamlPath := filepath.Join(dir, "runos.yaml")
	if err := os.WriteFile(yamlPath, []byte("app: smoke\n"), 0o644); err != nil {
		t.Fatalf("write yaml: %v", err)
	}

	srv := fakeConductorForDeploy(t, nil, map[string]string{
		"APP_NAME":     "smoke",
		"DATABASE_URL": "postgresql://server/has/this",
	}, nil, nil)
	svc := deploy.NewService(srv.URL, "tok", "mycluster3", "myacct")

	cfg := &deploy.DeployConfig{ID: "app03", App: "smoke", SecretEnv: ".smoke.env"}
	res, err := syncAppState(diskFiles(), testStatePhase(svc, srv.URL), cfg, yamlPath, "mycluster3", keepYAMLIDs)
	if err != nil {
		t.Fatalf("syncAppState: %v", err)
	}
	if len(res.secretLocalMissingServerHas) != 0 {
		t.Errorf("expected empty secretLocalMissingServerHas on fresh pull, got %v", res.secretLocalMissingServerHas)
	}
}

// equalStrings compares two string slices for equality (order matters).
// Avoids pulling reflect just for this.
func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// I3-D regression: syncAppState must swallow 404s on the three GETs
// against /apps/:id/{dependencies,secret-env-vars,env-vars} silently.
// On first deploy the AppDocument hasn't been minted yet (the upcoming
// PrepareDeployment will mint it), so 404 there is the happy path; the
// pre-fix surface emitted three "Warning: failed to fetch ..." lines
// that the user reads as a deploy failure. We assert the function
// returns no error and the result is the zero-value triple, so all
// three branches landed in the suppress path.
func TestSyncAppState_Suppresses404WarningsOnFirstDeploy(t *testing.T) {
	dir := t.TempDir()
	yamlPath := filepath.Join(dir, "runos.yaml")
	if err := os.WriteFile(yamlPath, []byte("app: smoke\n"), 0o644); err != nil {
		t.Fatalf("write yaml: %v", err)
	}
	// Server returns 404 for every /apps/:id/... endpoint.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"error":"App 'app03' not found"}`, http.StatusNotFound)
	}))
	t.Cleanup(srv.Close)

	svc := deploy.NewService(srv.URL, "tok", "mycluster3", "myacct")
	cfg := &deploy.DeployConfig{ID: "app03", App: "smoke", SecretEnv: ".smoke.env"}
	res, err := syncAppState(diskFiles(), testStatePhase(svc, srv.URL), cfg, yamlPath, "mycluster3", keepYAMLIDs)
	if err != nil {
		t.Fatalf("syncAppState should not propagate 404: %v", err)
	}
	if res == nil {
		t.Fatal("res unexpectedly nil")
	}
	if res.deps != nil {
		t.Errorf("deps should be nil on 404, got %v", res.deps)
	}
	if res.secretEnvVars != nil {
		t.Errorf("secretEnvVars should be nil on 404, got %v", res.secretEnvVars)
	}
	if res.envVars != nil {
		t.Errorf("envVars should be nil on 404, got %v", res.envVars)
	}
}

// ---------------------------------------------------------------------------
// sourceVersionFromPrepare, picks the id to record post-upload
// ---------------------------------------------------------------------------

func TestSourceVersionFromPrepare(t *testing.T) {
	tests := []struct {
		name string
		in   *deploy.PrepareResponse
		want string
	}{
		{
			name: "prefers CliUploadID when both are set",
			in:   &deploy.PrepareResponse{JobID: "job-x", CliUploadID: "upload-y"},
			want: "upload-y",
		},
		{
			name: "falls back to JobID for older conductor",
			in:   &deploy.PrepareResponse{JobID: "job-x"},
			want: "job-x",
		},
		{
			name: "empty when neither is set",
			in:   &deploy.PrepareResponse{},
			want: "",
		},
		{
			name: "nil response returns empty",
			in:   nil,
			want: "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := sourceVersionFromPrepare(tt.in); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// syncConfigFromPrepareResponse
// ---------------------------------------------------------------------------

// TestSyncConfigFromPrepareResponse_StripsClassOnceServiceIdAssigned pins
// the post-deploy cleanup: class is creation-shorthand, the server reads
// it on first-create and ignores it forever after. Once the requires
// entry has an id (i.e. the service exists), the local yaml has no
// reason to keep class around. Strip it on writeback so re-pulls and
// re-deploys produce a clean yaml.
func TestSyncConfigFromPrepareResponse_StripsClassOnceServiceIdAssigned(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "runos.yaml")

	cfg := &deploy.DeployConfig{
		App: "bedtime",
		ServicePortMappings: []deploy.ServicePortMapping{
			{Port: 3000, StandardHttps: boolPtr(true)},
		},
		Requires: map[string]deploy.ServiceRequirement{
			"bedtime-db": {
				Type:  "postgresql",
				Class: "postgresql.c0.beff",
				Config: map[string]any{
					"databaseName":     "bedtime",
					"databaseUsername": "bedtime",
				},
				Env: map[string]string{"url": "DATABASE_URL"},
			},
		},
	}
	if err := deploy.SaveConfig(configPath, cfg); err != nil {
		t.Fatalf("seed yaml: %v", err)
	}

	prep := &deploy.PrepareResponse{
		AppID: "u3yhf",
		Services: []deploy.ProvisionedService{
			{Alias: "bedtime-db", ID: "latnu", Type: "postgresql", IsNew: true},
		},
	}
	if err := syncConfigFromPrepareResponse(diskFiles(), cfg, configPath, prep, "mycluster3", "myacct"); err != nil {
		t.Fatalf("syncConfigFromPrepareResponse: %v", err)
	}

	got := cfg.Requires["bedtime-db"]
	if got.ID != "latnu" {
		t.Errorf("ID should be populated; got %+v", got)
	}
	if got.Class != "" {
		t.Errorf("class should be stripped after id is assigned; got %q", got.Class)
	}
	// Config and env are server-authoritative but kept in the writeback
	// path so the subsequent yaml round-trip stays clean.
	if got.Config["databaseName"] != "bedtime" {
		t.Errorf("config should survive class stripping; got %+v", got.Config)
	}
	if got.Env["url"] != "DATABASE_URL" {
		t.Errorf("env should survive class stripping; got %+v", got.Env)
	}

	// On disk: class line gone, every other field intact.
	raw, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatalf("read yaml: %v", err)
	}
	if strings.Contains(string(raw), "class:") {
		t.Errorf("yaml on disk should not contain class: after writeback; got:\n%s", raw)
	}
	if !strings.Contains(string(raw), "id: latnu") {
		t.Errorf("yaml on disk should contain id: latnu; got:\n%s", raw)
	}
}

// TestSyncConfigFromPrepareResponse_StripsLeftoverClassOnReDeploy covers
// the case where a previously-deployed app's yaml still has class set
// (e.g. user pulled before class-stripping landed, or wrote it manually).
// A re-deploy where the requires entry already has an id should also
// clear the field so the persisted yaml stays in good shape.
func TestSyncConfigFromPrepareResponse_StripsLeftoverClassOnReDeploy(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "runos.yaml")

	cfg := &deploy.DeployConfig{
		App: "bedtime",
		ID:  "u3yhf",
		ServicePortMappings: []deploy.ServicePortMapping{
			{Port: 3000, StandardHttps: boolPtr(true)},
		},
		Requires: map[string]deploy.ServiceRequirement{
			"bedtime-db": {
				ID:    "latnu",
				Type:  "postgresql",
				Class: "postgresql.c0.beff", // leftover from earlier
			},
		},
	}
	if err := deploy.SaveConfig(configPath, cfg); err != nil {
		t.Fatalf("seed yaml: %v", err)
	}

	// Re-deploy: prepResp.Services may be empty (no new services to
	// provision) yet the writeback still walks Requires and cleans up
	// the leftover class.
	prep := &deploy.PrepareResponse{AppID: "u3yhf", Services: nil}
	if err := syncConfigFromPrepareResponse(diskFiles(), cfg, configPath, prep, "mycluster3", "myacct"); err != nil {
		t.Fatalf("syncConfigFromPrepareResponse: %v", err)
	}

	if cfg.Requires["bedtime-db"].Class != "" {
		t.Errorf("leftover class should be stripped on re-deploy; got %q", cfg.Requires["bedtime-db"].Class)
	}
}

// boolPtr returns a pointer to b for the StandardHttps field which
// uses a *bool to disambiguate "false set explicitly" from "not set".
func boolPtr(b bool) *bool { return &b }

// ---------------------------------------------------------------------------
// mergeServerEnvIntoLocalFile — pre-deploy pull semantics
// ---------------------------------------------------------------------------
//
// The merge is local-wins (so a user's deploy-time edit isn't clobbered) and
// additive on missing server keys (so a teammate's console-set env shows up
// locally). These tests lock in each scenario the deploy flow walks through.

// readEnvForMergeTest parses the merged env file back into a map for assertion.
func readEnvForMergeTest(t *testing.T, path string) map[string]string {
	t.Helper()
	got, err := deploy.LoadEnvFile(path)
	if err != nil {
		t.Fatalf("LoadEnvFile: %v", err)
	}
	if got == nil {
		got = map[string]string{}
	}
	return got
}

// User edited APP_VERSION locally (the dominant deploy path). Local must be
// preserved verbatim so the deploy that follows pushes the new value up.
// Pre-fix, this case errored out as a "conflict" and printed a misleading
// "pre-deploy sync failed" warning.
func TestMergeServerEnvIntoLocalFile_LocalWinsOnDivergentValue(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".env")
	if err := os.WriteFile(path, []byte("APP_VERSION=0.1.3\n"), 0600); err != nil {
		t.Fatalf("write local: %v", err)
	}

	missing, err := diskFiles().mergeServerEnvIntoLocalFile(path, map[string]string{"APP_VERSION": "0.1.2"}, ".env", "env vars")
	if err != nil {
		t.Fatalf("merge errored on a value mismatch (should be a no-op now): %v", err)
	}
	if len(missing) != 0 {
		t.Errorf("missing should be empty (no server-only keys), got %v", missing)
	}
	got := readEnvForMergeTest(t, path)
	if got["APP_VERSION"] != "0.1.3" {
		t.Errorf("local edit was clobbered: got APP_VERSION=%q, want 0.1.3", got["APP_VERSION"])
	}
}

// Server-only keys (teammate added LOG_LEVEL via console) get pulled DOWN
// into the local file so the next deploy ships them. `missing` reports the
// pulled keys so the post-deploy `warnLocalDeletions` can flag the
// genuinely-surprising case-E (user *deleted* a key, deploy re-added it).
func TestMergeServerEnvIntoLocalFile_AdditiveOnServerOnlyKeys(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".env")
	if err := os.WriteFile(path, []byte("APP_VERSION=0.1.2\n"), 0600); err != nil {
		t.Fatalf("write local: %v", err)
	}

	server := map[string]string{"APP_VERSION": "0.1.2", "LOG_LEVEL": "debug"}
	missing, err := diskFiles().mergeServerEnvIntoLocalFile(path, server, ".env", "env vars")
	if err != nil {
		t.Fatalf("merge: %v", err)
	}
	if len(missing) != 1 || missing[0] != "LOG_LEVEL" {
		t.Errorf("missing should be [LOG_LEVEL], got %v", missing)
	}
	got := readEnvForMergeTest(t, path)
	if got["LOG_LEVEL"] != "debug" {
		t.Errorf("LOG_LEVEL should be merged into local, got %q", got["LOG_LEVEL"])
	}
	if got["APP_VERSION"] != "0.1.2" {
		t.Errorf("APP_VERSION preserved, got %q", got["APP_VERSION"])
	}
}

// Local file matches server exactly — the merge is a no-op and we should NOT
// touch the file (mtime preservation, no spurious git diff on every deploy).
func TestMergeServerEnvIntoLocalFile_NoOpWhenLocalMatchesServer(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".env")
	if err := os.WriteFile(path, []byte("APP_VERSION=0.1.2\n"), 0600); err != nil {
		t.Fatalf("write local: %v", err)
	}
	statBefore, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	mtimeBefore := statBefore.ModTime()

	if _, err := diskFiles().mergeServerEnvIntoLocalFile(path, map[string]string{"APP_VERSION": "0.1.2"}, ".env", "env vars"); err != nil {
		t.Fatalf("merge: %v", err)
	}

	statAfter, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat after: %v", err)
	}
	if !statAfter.ModTime().Equal(mtimeBefore) {
		t.Errorf("file mtime changed despite no-op merge (would create spurious git diffs)")
	}
}

// Regression test for I2-1b (TEST_LOG.md): writeProvisionedServiceYAMLs
// must route a 404 from services.Pull into the deferred bucket, not
// failed. The 404 happens on first-deploy of a brand-new
// requires.<alias>.class service because conductor's create work runs
// async; the show endpoint becomes 200 only after the deploy job
// progresses. The retry hook (--follow path) covers the actual write.
// Here we pin the classification logic so a future refactor can't
// regress it back to the alarming "Warning: write service yamls (some
// failed)" surface for the very common first-deploy path.
func TestIsAPINotFound_Typed404(t *testing.T) {
	apiErr := &dynacmd.APIError{StatusCode: http.StatusNotFound, Body: []byte(`{"error":"Service not found"}`)}
	if !isAPINotFound(apiErr) {
		t.Fatalf("expected isAPINotFound to be true for typed 404")
	}
	wrapped := fmt.Errorf("fetch mysql/pug3s: %w", apiErr)
	if !isAPINotFound(wrapped) {
		t.Fatalf("expected isAPINotFound to unwrap and detect 404")
	}
}

func TestIsAPINotFound_Other(t *testing.T) {
	cases := []error{
		nil,
		errors.New("plain error"),
		&dynacmd.APIError{StatusCode: http.StatusInternalServerError, Body: []byte(`x`)},
		&dynacmd.APIError{StatusCode: http.StatusUnauthorized, Body: []byte(`x`)},
	}
	for _, e := range cases {
		if isAPINotFound(e) {
			t.Errorf("isAPINotFound(%v) = true, want false", e)
		}
	}
}

// I3-D regression: syncAppState (env-vars / secret-env-vars /
// dependencies) and stampSynthesizedResources (synthesized RRC) all
// fetch via the deploy.Service GET methods. On first deploy the
// AppDocument hasn't been minted yet so the conductor returns 404 +
// "App 'xxx' not found". The classifier must recognise both error
// shapes (deploy.APIError and dynacmd.APIError) so the suppressing
// branch fires and the user doesn't see three scary warnings on what
// is actually the happy path. Without this, the deploy looks like it's
// failing.
func TestIsAPINotFound_DeployAPIError(t *testing.T) {
	deployErr := &deploy.APIError{StatusCode: http.StatusNotFound, Body: []byte(`{"error":"App 'xxx' not found"}`)}
	if !isAPINotFound(deployErr) {
		t.Fatalf("expected isAPINotFound to recognise deploy.APIError 404")
	}
	wrapped := fmt.Errorf("fetch app: %w", deployErr)
	if !isAPINotFound(wrapped) {
		t.Fatalf("expected isAPINotFound to unwrap deploy.APIError")
	}
	other := &deploy.APIError{StatusCode: http.StatusInternalServerError, Body: []byte(`x`)}
	if isAPINotFound(other) {
		t.Fatalf("non-404 deploy.APIError must not classify as 404")
	}
}

// I3-A regression: writeDeployIaCArtifacts must honour the resolved
// envFilename. A user with explicit `env: plain.env` in their yaml
// already has plain.env on disk; the placeholder must NOT land at the
// canonical `runos.<cid>.<id>.config.env` path because the dead file
// would forever mismatch the user's actual env file and conductor
// would never pick it up.
func TestWriteDeployIaCArtifacts_HonoursExplicitEnvFilename(t *testing.T) {
	dir := t.TempDir()
	// User's explicit env file already on disk.
	explicitPath := filepath.Join(dir, "plain.env")
	if err := os.WriteFile(explicitPath, []byte("FOO=bar\n"), 0644); err != nil {
		t.Fatalf("seed plain.env: %v", err)
	}
	writeDeployIaCArtifacts(dir, "plain.env", os.Stdout)
	// Explicit file untouched (existence-check skipped the write).
	body, err := os.ReadFile(explicitPath)
	if err != nil {
		t.Fatalf("read plain.env: %v", err)
	}
	if string(body) != "FOO=bar\n" {
		t.Errorf("explicit env file mutated: %q", string(body))
	}
	// Dead canonical placeholder must NOT exist.
	canonical := filepath.Join(dir, "runos.k1.ab12c.config.env")
	if _, err := os.Stat(canonical); !os.IsNotExist(err) {
		t.Errorf("canonical placeholder should not be written when user has explicit env path: stat err=%v", err)
	}
}

// I3-A complement: when the user has no explicit `env:` field, the
// canonical placeholder is written as before. This is the fresh-deploy
// happy path; the function passes the canonical filename in directly.
func TestWriteDeployIaCArtifacts_WritesCanonicalWhenNoExplicit(t *testing.T) {
	dir := t.TempDir()
	canonicalLeaf := "runos.k1.ab12c.config.env"
	writeDeployIaCArtifacts(dir, canonicalLeaf, os.Stdout)
	canonical := filepath.Join(dir, canonicalLeaf)
	body, err := os.ReadFile(canonical)
	if err != nil {
		t.Fatalf("expected canonical placeholder to be written: %v", err)
	}
	if !strings.Contains(string(body), "ConfigMap-backed env vars") {
		t.Errorf("placeholder header missing from canonical placeholder: %q", string(body))
	}
}

// I3-A complement: empty envFilename short-circuits the placeholder
// write entirely (still writes .dockerignore). Catches a regression
// where the function would join "" and create a plain `configDir`
// path, mis-stat it, and emit a confusing warning.
func TestWriteDeployIaCArtifacts_EmptyEnvFilenameSkipsPlaceholder(t *testing.T) {
	dir := t.TempDir()
	writeDeployIaCArtifacts(dir, "", os.Stdout)
	// .dockerignore should still appear (separate from env placeholder).
	if _, err := os.Stat(filepath.Join(dir, ".dockerignore")); err != nil {
		t.Errorf(".dockerignore should be written even when envFilename is empty: %v", err)
	}
	// No env file should appear at any name.
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".env") || strings.HasSuffix(e.Name(), ".config.env") {
			t.Errorf("unexpected env file written: %s", e.Name())
		}
	}
}

// Fresh checkout: local env file doesn't exist yet, server has env vars.
// Pull must materialise the file with server's values so the deploy body
// has customEnvVars populated. Without this, conductor would interpret a
// missing customEnvVars in the deploy body as "user wants empty ConfigMap"
// and wipe the server's env on every deploy from a fresh clone.
func TestMergeServerEnvIntoLocalFile_MaterializesFileOnFreshCheckout(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".env")
	// Note: file deliberately does NOT exist on disk.

	server := map[string]string{"APP_VERSION": "0.1.2", "LOG_LEVEL": "info"}
	missing, err := diskFiles().mergeServerEnvIntoLocalFile(path, server, ".env", "env vars")
	if err != nil {
		t.Fatalf("merge: %v", err)
	}
	// Fresh-checkout case: missing is empty by design (defensive — can't
	// retroactively claim "user deleted these" when the file never existed).
	if len(missing) != 0 {
		t.Errorf("missing should be empty on first materialisation, got %v", missing)
	}
	got := readEnvForMergeTest(t, path)
	if got["APP_VERSION"] != "0.1.2" || got["LOG_LEVEL"] != "info" {
		t.Errorf("file should be materialised with server values, got %v", got)
	}
}
