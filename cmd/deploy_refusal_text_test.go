package cmd

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/apps"
)

const refusalSiteAppID = "ab123"

// pulledAppYAML is the id/cid/aid-carrying yaml shape preDeployDriftCheck
// and preDeployCodeDriftCheck need to treat configPath as a pulled-app
// manifest (so their gates actually run instead of skipping as fresh).
const pulledAppYAML = "app: demo\nid: " + refusalSiteAppID + "\ncid: k1\naid: acc1\ndeployType: cli\nport: 3000\n"

// refusalSiteServer answers status to exactly failPath, an empty list of
// custom domains, and 404 to everything else. deploy-state answers 404 too unless it is failPath,
// so each pre-deploy read takes its own route and only the one site
// under test is refused.
func refusalSiteServer(t *testing.T, failPath string, status int) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == failPath {
			w.WriteHeader(status)
			w.Write([]byte(`{"error":"refused"}`))
			return
		}
		if r.URL.Path == "/acc1/domains" {
			w.Write([]byte(`{"domains":[]}`))
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// refusalSite is one place a pre-deploy read or the preparation can be
// refused. Until story 491 each of these appended a hint naming the
// retired mode to a 401 or a 403.
type refusalSite struct {
	name     string
	failPath string
	yaml     string // "" runs the --app branch
	flags    map[string]string
	setup    func(t *testing.T, dir string)
}

const plainAppYAML = "app: demo\nid: " + refusalSiteAppID + "\ndeployType: cli\nport: 3000\n"

var refusalSites = []refusalSite{
	{name: "--app branch's app read", failPath: "/acc1/k1/apps/" + refusalSiteAppID,
		flags: map[string]string{"app": refusalSiteAppID, "sha": strings.Repeat("a", 40)}},
	{name: "drift check's app read", failPath: "/acc1/k1/apps/" + refusalSiteAppID, yaml: pulledAppYAML},
	{name: "code drift check with --force", failPath: "/acc1/k1/apps/" + refusalSiteAppID + "/cli-archives",
		// No cid/aid: the drift check skips, so only the code drift check runs.
		yaml:  plainAppYAML,
		flags: map[string]string{"force": "true"},
		setup: func(t *testing.T, dir string) {
			if err := apps.WriteSourceVersion(dir, "k1", refusalSiteAppID, "v1"); err != nil {
				t.Fatalf("write source version sidecar: %v", err)
			}
		}},
	{name: "env sync's dependencies read", failPath: "/acc1/k1/apps/" + refusalSiteAppID + "/dependencies", yaml: plainAppYAML},
	{name: "env sync's env-vars read", failPath: "/acc1/k1/apps/" + refusalSiteAppID + "/env-vars", yaml: plainAppYAML},
	{name: "app-scoped preparation", failPath: "/acc1/k1/apps/" + refusalSiteAppID + "/prepare-cli-deployment", yaml: plainAppYAML},
	{name: "broad preparation", failPath: "/acc1/k1/prepare-cli-deployment", yaml: "app: demo\nport: 3000\n"},
	{name: "deploy-state itself", failPath: "/acc1/k1/apps/" + refusalSiteAppID + "/deploy-state", yaml: pulledAppYAML},
}

// TestRunDeploy_RefusalsNameNoRetiredMode is story 491 test 2 for the
// former hint sites (criterion 3): a 401 or a 403 at each site reaches
// the caller with its status, and no line of output and no error names
// the retired mode.
func TestRunDeploy_RefusalsNameNoRetiredMode(t *testing.T) {
	for _, site := range refusalSites {
		for _, status := range []int{http.StatusUnauthorized, http.StatusForbidden} {
			t.Run(site.name+" "+strconv.Itoa(status), func(t *testing.T) {
				srv := refusalSiteServer(t, site.failPath, status)
				setupDeployTestEnv(t, srv.URL)
				t.Setenv("RUNOS_SCOPED", "")
				os.Unsetenv("RUNOS_SCOPED")

				flags := map[string]string{"cid": "k1", "yes": "true"}
				for k, v := range site.flags {
					flags[k] = v
				}
				if site.yaml != "" {
					yamlPath := writeDeployFixture(t, site.yaml)
					flags["config"] = yamlPath
					if site.setup != nil {
						site.setup(t, filepath.Dir(yamlPath))
					}
				}
				c := newDeployTestCmd()
				for k, v := range flags {
					if err := c.Flags().Set(k, v); err != nil {
						t.Fatalf("set --%s: %v", k, err)
					}
				}
				var runErr error
				var stdout string
				stderr := captureStderr(t, func() {
					stdout = captureStdout(t, func() { runErr = runDeploy(c, nil) })
				})
				out := stdout + stderr
				if runErr != nil {
					out += runErr.Error()
				}
				if !strings.Contains(out, strconv.Itoa(status)) {
					t.Errorf("the %d refusal did not reach the caller:\n%s", status, out)
				}
				assertNoRetiredModeText(t, "deploy output", out)
			})
		}
	}
}
