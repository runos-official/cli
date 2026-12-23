package cmd

import (
	"net/http"
	"strings"
	"testing"
)

// FCR 1368: a failed upload left a new app and a waiting job, and the error named neither.
func TestAFailedUploadNamesWhatStaysOnTheServer(t *testing.T) {
	const cancel, remove = "runos jobs cancel job-1", "runos apps delete " + worldAppID + " --cid k1"
	for _, tc := range []struct {
		name, yaml string
		newApp     bool
	}{
		{"an existing app", dryRunYAML, false},
		{"a new app", strings.Replace(dryRunYAML, "id: "+worldAppID+"\n", "", 1), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newStateWorld(t)
			w.status[routeUpload] = http.StatusBadGateway
			run := runDeployInWorld(t, w, tc.yaml, map[string]string{"force": "true"})
			if run.err == nil || !strings.HasPrefix(run.err.Error(), "failed to upload archive: ") {
				t.Fatalf("err = %v, want the failed upload first", run.err)
			}
			if !strings.Contains(run.err.Error(), cancel) {
				t.Errorf("the error does not say %q:\n%v", cancel, run.err)
			}
			if strings.Contains(run.err.Error(), remove) != tc.newApp {
				t.Errorf("the error names the removal of the app: want %v:\n%v", tc.newApp, run.err)
			}
		})
	}
}
