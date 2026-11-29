package cmd

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/deploy"
)

// TestPrepareDeployment_NoAppIDUsesBroadRoute (story 491, ruling S2): a
// deploy that names no app calls the broad, cluster-scoped preparation
// route, the one route that can create an app.
func TestPrepareDeployment_NoAppIDUsesBroadRoute(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"jobId":"job-1","appId":"app01","uploadUrl":"/u","token":"t","expiresAt":"2099-01-01T00:00:00Z"}`))
	}))
	t.Cleanup(srv.Close)

	svc := deploy.NewService(srv.URL, "t", "cid1", "aid1")
	cfg := &deploy.DeployConfig{App: "myapp"}

	if _, err := prepareDeployment(svc, cfg); err != nil {
		t.Fatalf("prepareDeployment: %v", err)
	}

	want := "/aid1/cid1/prepare-cli-deployment"
	if len(paths) != 1 || paths[0] != want {
		t.Errorf("paths = %v, want exactly [%s]", paths, want)
	}
}

// TestPrepareDeployment_AppIDUsesTheAppRouteOnly (story 491, ruling
// S2): a deploy that names an app calls that app's own preparation
// route only, never the broad one in either spelling, also when a
// requires entry has no id yet.
func TestPrepareDeployment_AppIDUsesTheAppRouteOnly(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"jobId":"job-1","appId":"app01","uploadUrl":"/u","token":"t","expiresAt":"2099-01-01T00:00:00Z"}`))
	}))
	t.Cleanup(srv.Close)

	svc := deploy.NewService(srv.URL, "t", "cid1", "aid1")
	cfg := &deploy.DeployConfig{App: "myapp", ID: "app01", Requires: map[string]deploy.ServiceRequirement{
		"db": {Type: "postgres"},
	}}

	if _, err := prepareDeployment(svc, cfg); err != nil {
		t.Fatalf("prepareDeployment: %v", err)
	}

	want := "/aid1/cid1/apps/app01/prepare-cli-deployment"
	if len(paths) != 1 || paths[0] != want {
		t.Errorf("paths = %v, want exactly [%s]", paths, want)
	}
	for _, p := range paths {
		if p == "/aid1/cid1/prepare-cli-deployment" || p == "/aid1/cid1/prepareCliDeployment" {
			t.Errorf("a deploy that names an app must never hit the broad route; paths = %v", paths)
		}
	}
}

// TestPrepareDeployment_ExplainsAppRouteRefusal pins findings
// 1352/1408: a refusal from the app's own route is final (no fallback)
// and carries ExplainAppPrepareRefusal's hint after the server's text.
func TestPrepareDeployment_ExplainsAppRouteRefusal(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		w.Write([]byte(`{"code":"authz.cannot_reconfigure"}`))
	}))
	t.Cleanup(srv.Close)

	svc := deploy.NewService(srv.URL, "t", "cid1", "aid1")
	cfg := &deploy.DeployConfig{App: "myapp", ID: "app01", Requires: map[string]deploy.ServiceRequirement{
		"db": {ID: "svc-1", Type: "postgres", Class: "new-class"},
	}}

	_, err := prepareDeployment(svc, cfg)
	if err == nil {
		t.Fatal("expected a refusal, got nil")
	}
	if !strings.HasPrefix(err.Error(), "API error (403)") || !strings.Contains(err.Error(), "may not resize or reconfigure") {
		t.Errorf("error = %v, want the server's text, then the resize/reconfigure hint", err)
	}
}

// TestPrepareDeployment_RefusesMismatchedTarget pins findings
// 1328/1354/1391 end to end through prepareDeployment: a response
// naming a different app than the one requested refuses before the
// caller (runDeploy) ever reaches syncConfigFromPrepareResponse,
// archive creation, or upload.
func TestPrepareDeployment_RefusesMismatchedTarget(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"jobId":"job-1","appId":"app02","uploadUrl":"/u","token":"t","expiresAt":"2099-01-01T00:00:00Z"}`))
	}))
	t.Cleanup(srv.Close)

	svc := deploy.NewService(srv.URL, "t", "cid1", "aid1")
	cfg := &deploy.DeployConfig{App: "myapp", ID: "app01"}

	if _, err := prepareDeployment(svc, cfg); err == nil {
		t.Fatal("expected a refusal for a mismatched app id, got nil")
	}
}
