package cmd

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// TestRunDeploy_AppFlagRefusesNonVCSApp (finding 1434 instance 1):
// `runos deploy --app <id> --sha <sha>` reads the app's deployType and
// refuses locally, never dispatching POST /apps/:id/deploy, when the
// app is not VCS-shaped. Since story 491 this holds for every
// credential.
func TestRunDeploy_AppFlagRefusesNonVCSApp(t *testing.T) {
	const appID = "ab123"
	log := &deployRequestLog{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		log.record(r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/acc1/k1/apps/" + appID:
			w.Write([]byte(`{"id":"` + appID + `","deployType":"cli"}`))
		case "/acc1/k1/apps/" + appID + "/deploy-state":
			// An older server: the app read falls back to GET /apps/:id.
			http.NotFound(w, r)
		default:
			t.Errorf("unexpected request to %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	setupDeployTestEnv(t, srv.URL)

	c := newDeployTestCmd()
	for flag, val := range map[string]string{"app": appID, "sha": strings.Repeat("a", 40), "cid": "k1"} {
		if err := c.Flags().Set(flag, val); err != nil {
			t.Fatalf("set %s flag: %v", flag, err)
		}
	}

	err := runDeploy(c, nil)
	if err == nil {
		t.Fatal("expected a local refusal for a non-VCS app, got nil")
	}
	if !strings.Contains(err.Error(), "only valid for VCS-deployed apps") {
		t.Errorf("error = %q, want the non-VCS refusal message", err.Error())
	}
	if log.hit("/acc1/k1/apps/" + appID + "/deploy") {
		t.Errorf("must never dispatch VCS deploy for a non-VCS app; saw %v", log.paths)
	}
}

// TestRunDeploy_DeployTypeInferenceToleratesLookupFailure (finding 1434
// instance 2): a failed or denied app read while inferring deployType
// for a yaml that predates the field does not abort the deploy:
// deployType stays empty and the deploy proceeds down the CLI-upload
// path.
//
// Only that first read fails here. The node-tag question reads the app again,
// and a deploy that cannot read the tags stops on purpose (FCR 4107, see
// TestADeployThatCannotReadTheNodeTagsIsRefused).
func TestRunDeploy_DeployTypeInferenceToleratesLookupFailure(t *testing.T) {
	const appID = "ab123"
	log := &deployRequestLog{}
	var lookedUp atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		log.record(r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/acc1/k1/apps/"+appID:
			if lookedUp.CompareAndSwap(false, true) {
				w.WriteHeader(http.StatusInternalServerError)
				w.Write([]byte(`{"error":"internal"}`))
				return
			}
			w.Write([]byte(`{"id":"` + appID + `","deployType":"cli"}`))
		case strings.HasSuffix(r.URL.Path, "/prepare-cli-deployment"):
			w.Write([]byte(`{"jobId":"job-1","appId":"` + appID + `","uploadUrl":"/upload","token":"t","expiresAt":"2099-01-01T00:00:00Z"}`))
		case r.URL.Path == "/upload":
			w.WriteHeader(http.StatusOK)
		case r.URL.Path == "/acc1/domains":
			w.Write([]byte(`{"domains":[]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	setupDeployTestEnv(t, srv.URL)

	yamlPath := writeDeployFixture(t, "app: demo\nid: "+appID+"\nport: 3000\n")

	c := newDeployTestCmd()
	for flag, val := range map[string]string{"config": yamlPath, "cid": "k1"} {
		if err := c.Flags().Set(flag, val); err != nil {
			t.Fatalf("set %s flag: %v", flag, err)
		}
	}

	if err := runDeploy(c, nil); err != nil {
		t.Fatalf("runDeploy: %v (a failed deployType lookup must not abort the deploy)", err)
	}
	if !log.hit("/upload") {
		t.Errorf("expected the deploy to proceed to upload despite the failed lookup; saw %v", log.paths)
	}
}
