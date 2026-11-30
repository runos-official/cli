package apps

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"gopkg.in/yaml.v3"
)

const namesFixtureValue = "fixture-value-never-leaves-the-server"

// namesOnlyDiffServer answers the drift report's reads. The value read
// and deploy-state answer the statuses given (-1 closes the connection);
// secret-env-keys always answers 403, the answer a key holding only
// apps.deploy gets. It records every path.
func namesOnlyDiffServer(t *testing.T, raw map[string]any, valueStatus int, values map[string]string, stateStatus int, stateBody string) (*httptest.Server, func(string) int) {
	t.Helper()
	var mu sync.Mutex
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		mu.Lock()
		paths = append(paths, p)
		mu.Unlock()
		hangUp := func() {
			if hj, ok := w.(http.Hijacker); ok {
				if c, _, err := hj.Hijack(); err == nil {
					c.Close()
				}
			}
		}
		switch {
		case strings.HasSuffix(p, "/secret-env-keys"):
			w.WriteHeader(http.StatusForbidden)
		case strings.HasSuffix(p, "/secret-env-vars"):
			switch valueStatus {
			case -1:
				hangUp()
			case http.StatusOK:
				writeJSON(t, w, 200, map[string]any{"envVars": values})
			default:
				w.WriteHeader(valueStatus)
			}
		case strings.HasSuffix(p, "/deploy-state"):
			switch stateStatus {
			case -1:
				hangUp()
			case 0, http.StatusOK:
				w.Write([]byte(stateBody))
			default:
				w.WriteHeader(stateStatus)
			}
		case strings.HasSuffix(p, "/env-vars"):
			writeJSON(t, w, 200, map[string]string{})
		case strings.HasSuffix(p, "/secret-files"):
			writeJSON(t, w, 200, map[string]any{"files": []SecretFileSummary{}})
		case strings.HasSuffix(p, "/overrides"):
			writeJSON(t, w, 200, []OverrideSummary{})
		case strings.HasSuffix(p, "/requires"):
			writeJSON(t, w, 200, map[string]ServiceRequirement{})
		default:
			writeJSON(t, w, 200, raw)
		}
	}))
	t.Cleanup(srv.Close)
	count := func(suffix string) int {
		mu.Lock()
		defer mu.Unlock()
		n := 0
		for _, p := range paths {
			if strings.HasSuffix(p, suffix) {
				n++
			}
		}
		return n
	}
	return srv, count
}

func namesStateBody(keys, platform []string) string {
	b, _ := json.Marshal(map[string]any{
		"secretEnvKeys": map[string]any{"keys": keys, "platformInjectedKeys": platform},
		"capabilities":  map[string]any{"decideOnly": false, "envPreserved": false},
	})
	return string(b)
}

// namesDiffFixture writes an in-sync yaml and the local secret file
// (empty string: no file), and returns the local app and yaml path.
func namesDiffFixture(t *testing.T, raw map[string]any, localSecret string) (*PulledApp, string) {
	t.Helper()
	dir := t.TempDir()
	state := BuildServerStateForDiff(raw, "k1", "acc-1", nil, nil, nil, nil, map[string]ServiceRequirement{})
	state.SecretEnv = ".secret.env"
	yamlBytes, err := yaml.Marshal(state)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	yamlPath := filepath.Join(dir, "runos.yaml")
	if err := os.WriteFile(yamlPath, yamlBytes, 0o644); err != nil {
		t.Fatalf("write yaml: %v", err)
	}
	if localSecret != "" {
		if err := os.WriteFile(filepath.Join(dir, ".secret.env"), []byte(localSecret), 0o600); err != nil {
			t.Fatalf("write secret: %v", err)
		}
	}
	return &PulledApp{ID: "appid2", CID: "k1", AID: "acc-1", App: "pasteapp", SecretEnv: ".secret.env"}, yamlPath
}

func reportJSON(t *testing.T, r *DiffReport) map[string]any {
	t.Helper()
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatalf("marshal report: %v", err)
	}
	if strings.Contains(string(b), namesFixtureValue) {
		t.Errorf("report JSON carries a secret value: %s", b)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("unmarshal report: %v", err)
	}
	return m
}

var namesRaw = map[string]any{"id": "appid2", "name": "pasteapp", "replicas": float64(1)}

// TestBuildDiffReport_NamesOnly is story 489 criteria 1 and 3 for the
// drift report: with the value read refused, the report completes from
// deploy-state key names, names missing and extra keys, never says the
// secret section is in sync, and says in JSON that values were not
// compared.
func TestBuildDiffReport_NamesOnly(t *testing.T) {
	cases := []struct {
		name            string
		valueStatus     int
		localSecret     string
		stateStatus     int
		stateBody       string
		wantStatus      string
		wantServerOnly  []string
		wantLocalOnly   []string
		wantHasDrift    bool
		wantSecretInRes bool
	}{
		{
			name: "403, key sets differ", valueStatus: http.StatusForbidden,
			localSecret: "LOCAL_ONLY=x\n",
			stateBody:   namesStateBody([]string{"API_TOKEN", "DATABASE_URL"}, []string{"DATABASE_URL"}),
			wantStatus:  "drift", wantServerOnly: []string{"API_TOKEN"}, wantLocalOnly: []string{"LOCAL_ONLY"}, wantHasDrift: true,
		},
		{
			name: "401, key sets differ", valueStatus: http.StatusUnauthorized,
			localSecret: "LOCAL_ONLY=x\n",
			stateBody:   namesStateBody([]string{"API_TOKEN"}, nil),
			wantStatus:  "drift", wantServerOnly: []string{"API_TOKEN"}, wantLocalOnly: []string{"LOCAL_ONLY"}, wantHasDrift: true,
		},
		{
			name: "403, key sets match", valueStatus: http.StatusForbidden,
			localSecret: "API_TOKEN=whatever\n",
			stateBody:   namesStateBody([]string{"API_TOKEN", "DATABASE_URL"}, []string{"DATABASE_URL"}),
			wantStatus:  "keys_match",
		},
		{
			name: "403, local file absent", valueStatus: http.StatusForbidden,
			stateBody:  namesStateBody([]string{"API_TOKEN"}, nil),
			wantStatus: "local_missing", wantServerOnly: []string{"API_TOKEN"}, wantHasDrift: true,
		},
		{
			name: "403, deploy-state 404", valueStatus: http.StatusForbidden,
			localSecret: "API_TOKEN=x\n",
			stateStatus: http.StatusNotFound,
			wantStatus:  "names_unavailable",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv, count := namesOnlyDiffServer(t, namesRaw, tc.valueStatus, nil, tc.stateStatus, tc.stateBody)
			localApp, yamlPath := namesDiffFixture(t, namesRaw, tc.localSecret)
			report, err := BuildDiffReport(NewService(srv.URL, "tok", "k1", "acc-1"), localApp, yamlPath, "acc-1", "k1")
			if err != nil {
				t.Fatalf("BuildDiffReport: %v", err)
			}
			m := reportJSON(t, report)
			if v, ok := m["secretValuesCompared"]; !ok || v != false {
				t.Errorf("secretValuesCompared = %v (present %v), want false", v, ok)
			}
			sec, _ := m["secretEnv"].(map[string]any)
			if sec["status"] != tc.wantStatus {
				t.Errorf("secretEnv.status = %v, want %s", sec["status"], tc.wantStatus)
			}
			if sec["status"] == "in_sync" {
				t.Errorf("names-only report says secretEnv is in_sync")
			}
			if sec["unifiedDiff"] != nil {
				t.Errorf("names-only report carries a unified diff: %v", sec["unifiedDiff"])
			}
			assertNames(t, "serverOnlyKeys", sec["serverOnlyKeys"], tc.wantServerOnly)
			assertNames(t, "localOnlyKeys", sec["localOnlyKeys"], tc.wantLocalOnly)
			if got := report.HasDrift(); got != tc.wantHasDrift {
				t.Errorf("HasDrift = %v, want %v", got, tc.wantHasDrift)
			}
			if n := count("/secret-env-keys"); n != 0 {
				t.Errorf("secret-env-keys requested %d times", n)
			}
		})
	}
}

func assertNames(t *testing.T, field string, got any, want []string) {
	t.Helper()
	var names []string
	if arr, ok := got.([]any); ok {
		for _, v := range arr {
			names = append(names, v.(string))
		}
	}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Errorf("%s = %v, want %v", field, names, want)
	}
}

// TestBuildDiffReport_SecretReadErrorsAreErrors is story 489 criterion
// 5 for the drift report: a 5xx or a transport failure on either read
// aborts the report; it never becomes names-only or "no secrets".
func TestBuildDiffReport_SecretReadErrorsAreErrors(t *testing.T) {
	cases := []struct {
		name        string
		valueStatus int
		stateStatus int
	}{
		{"value read 500", http.StatusInternalServerError, 0},
		{"value read transport failure", -1, 0},
		{"deploy-state 500", http.StatusForbidden, http.StatusInternalServerError},
		{"deploy-state transport failure", http.StatusForbidden, -1},
		{"deploy-state 403", http.StatusForbidden, http.StatusForbidden},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv, _ := namesOnlyDiffServer(t, namesRaw, tc.valueStatus, nil, tc.stateStatus, namesStateBody([]string{"API_TOKEN"}, nil))
			localApp, yamlPath := namesDiffFixture(t, namesRaw, "API_TOKEN=x\n")
			report, err := BuildDiffReport(NewService(srv.URL, "tok", "k1", "acc-1"), localApp, yamlPath, "acc-1", "k1")
			if err == nil {
				t.Fatalf("BuildDiffReport returned a report (secretEnv=%v); want an error", report.SecretEnv.Status)
			}
		})
	}
}

// TestBuildDiffReport_ValueReadUnchanged is story 489 criterion 4 for
// the drift report: a credential that can read values gets the value
// diff, secretValuesCompared true, and no deploy-state request.
func TestBuildDiffReport_ValueReadUnchanged(t *testing.T) {
	srv, count := namesOnlyDiffServer(t, namesRaw, http.StatusOK, map[string]string{"API_TOKEN": "server-v"}, 0, "")
	localApp, yamlPath := namesDiffFixture(t, namesRaw, "API_TOKEN=local-v\n")
	report, err := BuildDiffReport(NewService(srv.URL, "tok", "k1", "acc-1"), localApp, yamlPath, "acc-1", "k1")
	if err != nil {
		t.Fatalf("BuildDiffReport: %v", err)
	}
	b, _ := json.Marshal(report)
	var m map[string]any
	json.Unmarshal(b, &m)
	if m["secretValuesCompared"] != true {
		t.Errorf("secretValuesCompared = %v, want true", m["secretValuesCompared"])
	}
	if report.SecretEnv.Status != StatusDrift || !strings.Contains(report.SecretEnv.UnifiedDiff, "server-v") {
		t.Errorf("value diff changed: status=%s diff=%q", report.SecretEnv.Status, report.SecretEnv.UnifiedDiff)
	}
	if n := count("/deploy-state"); n != 0 {
		t.Errorf("deploy-state requested %d times on the value path; want 0", n)
	}
}

// TestDiffReport_HasDriftNamesStatuses pins how the two names-only
// statuses read for the exit code.
func TestDiffReport_HasDriftNamesStatuses(t *testing.T) {
	base := func(s DiffStatus) *DiffReport {
		return &DiffReport{
			YAML: SectionDiff{Status: StatusInSync}, Env: SectionDiff{Status: StatusInSync},
			SecretFiles: SecretFilesDiff{Status: StatusInSync}, Overrides: OverridesDiff{Status: StatusInSync},
			SecretEnv: SectionDiff{Status: s},
		}
	}
	for _, tc := range []struct {
		status DiffStatus
		want   bool
	}{
		{DiffStatus("keys_match"), false},
		{DiffStatus("names_unavailable"), false},
		{StatusDrift, true},
	} {
		if got := base(tc.status).HasDrift(); got != tc.want {
			t.Errorf("HasDrift with secretEnv %s = %v, want %v", tc.status, got, tc.want)
		}
	}
}
