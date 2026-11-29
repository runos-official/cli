package cmd

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/deploy"
)

// TestRunDeploy_KeepsExplicitRequiresID is finding 1848 (FPL646 ruling
// S5: runos.yaml is the source of truth for requires). The server links
// db to pg1; the yaml asks for pg2. The upload must send pg2 in the
// preparation body, so Conductor classifies and decides the link change,
// and the yaml must still name pg2 after the run. Both pre-deploy and
// post-deploy syncs run, for a credential that reads secret values and
// for one that reads key names only.
func TestRunDeploy_KeepsExplicitRequiresID(t *testing.T) {
	for _, valueStatus := range []int{http.StatusOK, http.StatusForbidden} {
		t.Run(http.StatusText(valueStatus), func(t *testing.T) {
			w := newStateWorld(t)
			if valueStatus != http.StatusOK {
				w.status[routeSecretEnvVars] = valueStatus
				w.capabilities = map[string]any{"decideOnly": false, "envPreserved": true}
			}
			flags := map[string]string{"cid": "k1", "yes": "true", "force": "true", "follow": "true"}
			applyRetiredFlagMode(t, flags, "plain")
			yaml := "app: demo\nid: " + worldAppID + "\ncid: k1\naid: acc1\ndeployType: cli\n" +
				"servicePortMappings:\n  - port: 3000\n    standardHttps: true\n" +
				"requires:\n  db:\n    id: pg2\n    type: postgresql\n"
			srv := w.serve()
			setupDeployTestEnv(t, srv.URL)
			yamlPath := writeDeployFixture(t, yaml)
			flags["config"] = yamlPath
			c := newDeployTestCmd()
			for k, v := range flags {
				if err := c.Flags().Set(k, v); err != nil {
					t.Fatal(err)
				}
			}
			var runErr error
			captureStderr(t, func() { captureStdout(t, func() { runErr = runDeploy(c, nil) }) })
			if runErr != nil {
				t.Fatalf("deploy: %v", runErr)
			}

			w.mu.Lock()
			bodies := append([]string(nil), w.prepareBodies...)
			w.mu.Unlock()
			if len(bodies) != 1 {
				t.Fatalf("preparation requests = %d, want 1", len(bodies))
			}
			var body struct {
				Requires map[string]struct {
					ID string `json:"id"`
				} `json:"requires"`
			}
			if err := json.Unmarshal([]byte(bodies[0]), &body); err != nil {
				t.Fatalf("parse preparation body: %v\n%s", err, bodies[0])
			}
			if got := body.Requires["db"].ID; got != "pg2" {
				t.Errorf("preparation body requires.db.id = %q, want the yaml's pg2", got)
			}
			after, err := deploy.LoadConfig(yamlPath)
			if err != nil {
				t.Fatal(err)
			}
			if got := after.Requires["db"].ID; got != "pg2" {
				t.Errorf("runos.yaml requires.db.id after the deploy = %q, want pg2", got)
			}
			raw, _ := os.ReadFile(yamlPath)
			if strings.Contains(string(raw), "pg1") {
				t.Errorf("runos.yaml names the stored id pg1:\n%s", raw)
			}
		})
	}
}
