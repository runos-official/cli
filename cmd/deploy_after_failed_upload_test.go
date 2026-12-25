package cmd

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const newAppYAML = "app: demo\ncid: k1\nport: 3000\n"

// newAppWorld is a server on which nothing of the app ran yet. chosen is what
// the server chose for the app when the first deploy created it.
func newAppWorld(t *testing.T, chosen map[string]any) *stateWorld {
	w := newStateWorld(t)
	w.app = map[string]any{
		"id": worldAppID, "osid": "app-" + worldAppID, "name": "demo", "deployType": "cli",
		"servicePortMappings": []any{map[string]any{"port": 3000, "standardHttps": true}},
		"replicas":            1, "cpuRequestMc": 100, "cpuLimitMc": 500, "memoryRequestMb": 128, "memoryLimitMb": 256,
		"resourceRequirementClassId": "app.sl1.beff",
	}
	for name, value := range chosen {
		w.app[name] = value
	}
	none := []map[string]any{}
	w.envVars, w.secretEnvVars, w.secretKeys, w.injectedKeys = map[string]string{}, map[string]string{}, []string{}, []string{}
	w.secretFiles, w.overrides, w.requires, w.dependencies = none, none, map[string]any{}, none
	w.networkAccess, w.accountDomains, w.appDomains = none, none, none
	w.cliArchives = map[string]any{"cid": "k1", "appId": worldAppID, "appName": "demo", "archives": []any{}}
	return w
}

// yamlAfterAFailedUpload makes the first deploy of yaml, whose upload fails, and
// returns the runos.yaml that it leaves.
func yamlAfterAFailedUpload(t *testing.T, w *stateWorld, yaml string) string {
	t.Helper()
	w.status[routeUpload] = http.StatusBadGateway
	first := runDeployInWorld(t, w, yaml, nil)
	if first.err == nil || !strings.HasPrefix(first.err.Error(), "failed to upload archive: ") {
		t.Fatalf("first deploy: err = %v, want the failed upload", first.err)
	}
	delete(w.status, routeUpload)
	left, err := os.ReadFile(filepath.Join(first.dir, "runos.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(left), "id: "+worldAppID) {
		t.Fatalf("the first deploy did not write the app id:\n%s", left)
	}
	return string(left)
}

// After a failed first upload the CLI says that the next deploy uses the new
// app. The drift check stopped that deploy, because the server had chosen a
// resource class that runos.yaml does not name.
func TestTheDeployAfterAFailedFirstUploadUsesTheNewApp(t *testing.T) {
	const class = "resourceRequirementClassId app.sl1.beff"
	const custom = "cpuRequestMc 100, cpuLimitMc 500, memoryRequestMb 128, memoryLimitMb 256"
	failedBuild := []any{map[string]any{"cliUploadId": "up-1", "pushTime": "2026-01-01T00:00:00Z", "buildStatus": "failed"}}
	for _, tc := range []struct {
		name, lines string
		chosen      map[string]any
		archives    []any
		note        string // the values that the CLI names, because the yaml does not
	}{
		{name: "no resources in the yaml", note: class},
		{name: "the replicas of the class", lines: "replicas: 1\n", note: class},
		{name: "other replicas", lines: "replicas: 2\n", chosen: map[string]any{"replicas": 2, "resourceRequirementClassId": "custom"}, note: "resourceRequirementClassId custom, " + custom},
		{name: "a class with other replicas", lines: "resourceRequirementClassId: app.sl1.beff\nreplicas: 2\n", chosen: map[string]any{"replicas": 2, "resourceRequirementClassId": "custom"}, note: custom},
		{name: "a cluster domain", chosen: map[string]any{"clusterDomainId": "dom01"}, note: class + ", clusterDomainId dom01"},
		{name: "a class and a cluster domain", lines: "resourceRequirementClassId: app.sl1.beff\n", chosen: map[string]any{"clusterDomainId": "dom01"}, note: "clusterDomainId dom01"},
		{name: "a build that failed", lines: "replicas: 1\n", archives: failedBuild, note: class},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newAppWorld(t, tc.chosen)
			yaml := yamlAfterAFailedUpload(t, w, newAppYAML+tc.lines)
			if tc.archives != nil {
				w.cliArchives["archives"] = tc.archives
			}
			run := runDeployInWorld(t, w, yaml, nil)
			if run.err != nil {
				t.Fatalf("the next deploy stopped: %v\n%s\n%s", run.err, run.stdout, run.stderr)
			}
			if n := w.count(routeUpload); n != 2 {
				t.Errorf("%d uploads, want the failed one and a new one", n)
			}
			if want := "Note: chosen by the server, not in runos.yaml: " + tc.note + ". This deploy keeps it.\n"; !strings.Contains(run.stderr, want) {
				t.Errorf("stderr does not say %q:\n%s", want, run.stderr)
			}
		})
	}
}

// The check still stops a deploy that can overwrite what somebody set, and an
// app that ran.
func TestTheDeployAfterAFailedFirstUploadStillStops(t *testing.T) {
	archive := func(status string) []any {
		return []any{map[string]any{"cliUploadId": "up-1", "pushTime": "2026-01-01T00:00:00Z", "buildStatus": status}}
	}
	for _, tc := range []struct {
		name, lines string
		change      func(w *stateWorld)
	}{
		{"other replicas on the server", "replicas: 1\n", func(w *stateWorld) {
			w.app["replicas"], w.app["resourceRequirementClassId"] = 5, "custom"
		}},
		{"another class than the yaml names", "resourceRequirementClassId: app.sl1.beff\n", func(w *stateWorld) {
			w.app["resourceRequirementClassId"] = "app.sl2.beff"
		}},
		{"custom resources, and a yaml with only a class", "resourceRequirementClassId: app.sl1.beff\n", func(w *stateWorld) {
			w.app["cpuLimitMc"], w.app["resourceRequirementClassId"] = 900, "custom"
		}},
		{"a health check that the deploy would remove", "", func(w *stateWorld) { w.app["healthCheckPath"] = "/healthz" }},
		{"an app that ran", "", func(w *stateWorld) { w.cliArchives["archives"] = archive("success") }},
		{"an archive with an unknown build", "", func(w *stateWorld) { w.cliArchives["archives"] = archive("") }},
		{"archives that cannot be read", "", func(w *stateWorld) {
			w.stateStatus, w.status[routeCliArchives] = http.StatusNotFound, http.StatusServiceUnavailable
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newAppWorld(t, nil)
			yaml := yamlAfterAFailedUpload(t, w, newAppYAML+tc.lines)
			tc.change(w)
			run := runDeployInWorld(t, w, yaml, nil)
			if run.err == nil || !strings.Contains(run.err.Error(), "drift") {
				t.Fatalf("err = %v, want the drift check to stop the deploy", run.err)
			}
			if n := w.count(routePrepare); n != 1 {
				t.Errorf("%d preparations, want only the first", n)
			}
		})
	}
}
