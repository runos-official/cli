package deploy

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
)

// contractC reads one contract C fixture from testdata/contract_c.
func contractC(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "contract_c", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return b
}

func decisionTestConfig() *DeployConfig {
	replicas := 2
	https := true
	return &DeployConfig{
		App: "demo", ID: "ab123", CID: "k1", AID: "acc1", DeployType: "cli",
		Replicas:            &replicas,
		ServicePortMappings: []ServicePortMapping{{Port: 3000, StandardHttps: &https}},
		CustomEnvVars:       map[string]string{"LOG_LEVEL": "debug"},
		CustomSecretEnvVars: map[string]string{"API_TOKEN": "local"},
	}
}

func decodeObject(t *testing.T, b []byte) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("decode %s: %v", b, err)
	}
	return m
}

// The decide-only body is the real body plus one member (criterion 1).
func TestPrepareRequestBodyAddsOnlyDecideOnly(t *testing.T) {
	cfg := decisionTestConfig()
	real, err := prepareRequestBody(cfg, false)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if string(real) != string(plain) {
		t.Errorf("the real body is not the marshalled config:\n got %s\nwant %s", real, plain)
	}
	dry, err := prepareRequestBody(cfg, true)
	if err != nil {
		t.Fatal(err)
	}
	realObj, dryObj := decodeObject(t, real), decodeObject(t, dry)
	if _, has := realObj["decideOnly"]; has {
		t.Errorf("the real body carries decideOnly: %s", real)
	}
	if dryObj["decideOnly"] != true {
		t.Errorf("the dry-run body has decideOnly = %v, want true", dryObj["decideOnly"])
	}
	delete(dryObj, "decideOnly")
	if !reflect.DeepEqual(realObj, dryObj) {
		t.Errorf("the bodies differ beyond decideOnly:\n real %v\n dry  %v", realObj, dryObj)
	}
}

// decisionServer answers the app's preparation route with status and
// body and records each request.
type decisionServer struct {
	mu     sync.Mutex
	paths  []string
	bodies []string
}

func (d *decisionServer) serve(t *testing.T, status int, body []byte) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		d.mu.Lock()
		d.paths = append(d.paths, r.Method+" "+r.URL.Path)
		d.bodies = append(d.bodies, string(b))
		d.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		w.Write(body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestDecideExistingAppDeploymentReturnsTheServerDecision(t *testing.T) {
	fixture := contractC(t, "decide_refuse.json")
	d := &decisionServer{}
	srv := d.serve(t, http.StatusOK, fixture)
	svc := NewService(srv.URL, "tok", "k1", "acc1")

	got, err := svc.DecideExistingAppDeployment("ab123", decisionTestConfig())
	if err != nil {
		t.Fatalf("DecideExistingAppDeployment: %v", err)
	}
	if want := []string{"POST /acc1/k1/apps/ab123/prepare-cli-deployment"}; !reflect.DeepEqual(d.paths, want) {
		t.Errorf("requests = %v, want %v", d.paths, want)
	}
	if body := decodeObject(t, []byte(d.bodies[0])); body["decideOnly"] != true {
		t.Errorf("the request body has decideOnly = %v, want true", body["decideOnly"])
	}
	if got.Decision != "refuse" {
		t.Errorf("Decision = %q, want refuse", got.Decision)
	}
	if len(got.Changes) != 3 || got.Changes[1].Kind != "service.link" || got.Changes[2].Permission != "apps.services.create" || got.Changes[1].Code != "authz.permission_required" {
		t.Errorf("Changes = %+v, want the fixture's three changes", got.Changes)
	}
	if len(got.Notes) != 3 {
		t.Errorf("Notes = %v, want the fixture's three notes", got.Notes)
	}
	if string(got.Raw) != string(fixture) {
		t.Errorf("Raw is not the body as received")
	}
}

// An answer that is not a decision is an error, never a success: the
// server may have done a real preparation.
func TestDecideExistingAppDeploymentRefusesANonDecisionAnswer(t *testing.T) {
	rows := []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{"a real preparation (202 with job and token)", http.StatusAccepted,
			`{"jobId":"job-1","appId":"ab123","uploadUrl":"/upload","token":"upload-tok","expiresAt":"2099-01-01T00:00:00Z"}`,
			"real preparation"},
		{"a 200 that also carries a job", http.StatusOK,
			`{"decision":"permit","changes":[],"jobId":"job-1"}`, "real preparation"},
		{"a 200 with no decision", http.StatusOK, `{"changes":[]}`, "no decision"},
		{"a 200 with an unknown decision", http.StatusOK, `{"decision":"maybe","changes":[]}`, "no decision"},
		{"a body that is not JSON", http.StatusOK, `ok`, "parse"},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			d := &decisionServer{}
			srv := d.serve(t, row.status, []byte(row.body))
			svc := NewService(srv.URL, "tok", "k1", "acc1")
			got, err := svc.DecideExistingAppDeployment("ab123", decisionTestConfig())
			if err == nil {
				t.Fatalf("got %+v, want an error", got)
			}
			if !strings.Contains(err.Error(), row.want) {
				t.Errorf("err = %v, want it to contain %q", err, row.want)
			}
			if strings.Contains(err.Error(), "upload-tok") {
				t.Errorf("the error repeats the upload token: %v", err)
			}
		})
	}
}

func TestDecideExistingAppDeploymentErrorStatuses(t *testing.T) {
	t.Run("403 deploy.changes_refused is the typed refusal", func(t *testing.T) {
		d := &decisionServer{}
		srv := d.serve(t, http.StatusForbidden, contractC(t, "prepare_changes_refused.json"))
		_, err := NewService(srv.URL, "tok", "k1", "acc1").DecideExistingAppDeployment("ab123", decisionTestConfig())
		var refused *ChangesRefusedError
		if !errors.As(err, &refused) {
			t.Fatalf("err = %v, want *ChangesRefusedError", err)
		}
		var apiErr *APIError
		if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusForbidden {
			t.Errorf("the refusal does not unwrap to the 403 *APIError: %v", err)
		}
	})
	t.Run("500 is an *APIError", func(t *testing.T) {
		d := &decisionServer{}
		srv := d.serve(t, http.StatusInternalServerError, []byte(`{"error":"boom"}`))
		_, err := NewService(srv.URL, "tok", "k1", "acc1").DecideExistingAppDeployment("ab123", decisionTestConfig())
		var apiErr *APIError
		if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusInternalServerError {
			t.Errorf("err = %v, want a 500 *APIError", err)
		}
	})
}
