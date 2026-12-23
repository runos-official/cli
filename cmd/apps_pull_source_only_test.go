package cmd

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// runSourceOnlyPull runs apps pull --code-version for one app against a
// server whose archive download fails.
func runSourceOnlyPull(t *testing.T, version string, jsonOutput bool) (stdout string, err error) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/k1/apps"):
			_, _ = w.Write([]byte(`{"apps":[{"id":"` + worldAppID + `","name":"demo"}]}`))
		case strings.HasSuffix(r.URL.Path, "/cli-archives"):
			_ = json.NewEncoder(w).Encode(newStateWorld(t).cliArchives)
		default:
			http.Error(w, `{"error":"the archive store is down"}`, http.StatusBadGateway)
		}
	}))
	t.Cleanup(srv.Close)
	setupDeployTestEnv(t, srv.URL)

	c := &cobra.Command{Use: "pull"}
	for _, name := range []string{"cid", "app-id", "out", "code-version"} {
		c.Flags().String(name, "", "")
	}
	for _, name := range []string{"all", "force", "json", "code", "code-version-with-yaml", "no-services", "keep-env", "no-configpath-update"} {
		c.Flags().Bool(name, false, "")
	}
	set := map[string]string{"cid": "k1", "app-id": worldAppID, "out": t.TempDir(), "code-version": version}
	if jsonOutput {
		set["json"] = "true"
	}
	for name, value := range set {
		if err := c.Flags().Set(name, value); err != nil {
			t.Fatal(err)
		}
	}
	_ = captureStderr(t, func() {
		stdout = captureStdout(t, func() { err = runAppsPull(c, nil) })
	})
	return stdout, err
}

// FCR 2814: a pull that asked for one source archive and got none exited 0.
func TestASourceOnlyPullThatDeliversNothingFails(t *testing.T) {
	for name, row := range map[string]struct{ version, want string }{
		"the download fails":       {"up-1", "archive store is down"},
		"there is no such version": {"up-9", "no archive with cliUploadID"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := runSourceOnlyPull(t, row.version, false); err == nil || !strings.Contains(err.Error(), row.want) {
				t.Errorf("err = %v, want one that contains %q", err, row.want)
			}

			stdout, err := runSourceOnlyPull(t, row.version, true)
			if err == nil {
				t.Error("--json: the pull did not fail")
			}
			// One document, the same summary as before: the reason is in skipped[].
			var summary pullSummary
			if jsonErr := json.Unmarshal([]byte(stdout), &summary); jsonErr != nil {
				t.Fatalf("--json: stdout is not one JSON document: %v\n%s", jsonErr, stdout)
			}
			if len(summary.Skipped) != 1 || !strings.Contains(summary.Skipped[0].Reason, row.want) {
				t.Errorf("--json: skipped = %+v, want the reason %q", summary.Skipped, row.want)
			}
		})
	}
}
