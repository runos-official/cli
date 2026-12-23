package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/deploy"
)

// FCR 1164: a deploy wrote runos.yaml from the values that it had read at its start, so what the user
// saved while it ran was lost.
func TestAnEditOfTheYAMLDuringTheDeployStays(t *testing.T) {
	const note = "# written while the deploy ran\n"
	newApp := strings.Replace(dryRunYAML, "id: "+worldAppID+"\n", "", 1)
	for _, row := range []struct {
		name, before, edit string
		wantID             string
		untouched          bool
	}{
		{name: "an app that exists", before: dryRunYAML, edit: note + dryRunYAML + "replicas: 7\n", wantID: worldAppID},
		{name: "a new app gets its id", before: newApp, edit: note + newApp + "replicas: 7\n", wantID: worldAppID},
		{name: "an id that is empty", before: newApp, edit: note + newApp + "id:\nreplicas: 7\n", wantID: worldAppID},
		{name: "a file for another app now", before: dryRunYAML, edit: note + strings.Replace(dryRunYAML, worldAppID, "other", 1) + "replicas: 7\n", wantID: "other", untouched: true},
	} {
		t.Run(row.name, func(t *testing.T) {
			w := newStateWorld(t)
			w.onPrepare = func(dir string) { writeYAML(t, dir, row.edit) }
			run := runDeployInWorldWith(t, w, row.before, nil, map[string]string{"force": "true"})
			if run.err != nil {
				t.Fatalf("deploy: %v\n%s", run.err, run.stderr)
			}
			path := filepath.Join(run.dir, "runos.yaml")
			raw, _ := os.ReadFile(path)
			got, err := deploy.LoadConfig(path)
			if err != nil {
				t.Fatalf("%v\n%s", err, raw)
			}
			if got.Replicas == nil || *got.Replicas != 7 || !strings.Contains(string(raw), note) || got.ID != row.wantID {
				t.Errorf("the edit is lost, or the id is not %q:\n%s", row.wantID, raw)
			}
			if row.untouched != (string(raw) == row.edit) {
				t.Errorf("untouched = %v, want %v:\n%s", string(raw) == row.edit, row.untouched, raw)
			}
			if !row.untouched && got.Requires["db"].ID == "" {
				t.Errorf("the id of the service is not in the file:\n%s", raw)
			}
			if n := strings.Count(run.stderr, "runos.yaml changed while this deploy ran"); n != 1 {
				t.Errorf("%d warnings, want 1:\n%s", n, run.stderr)
			}
		})
	}
}

// An editor can save a file that is not complete. It stays, and the user gets the id by text.
func TestABrokenEditOfTheYAMLStaysToo(t *testing.T) {
	const broken = "app: [demo\n"
	w := newStateWorld(t)
	w.onPrepare = func(dir string) { writeYAML(t, dir, broken) }
	run := runDeployInWorldWith(t, w, dryRunYAML, nil, map[string]string{"force": "true"})
	if run.err != nil {
		t.Fatalf("deploy: %v\n%s", run.err, run.stderr)
	}
	if raw, _ := os.ReadFile(filepath.Join(run.dir, "runos.yaml")); string(raw) != broken {
		t.Errorf("the file was written over:\n%s", raw)
	}
	if !strings.Contains(run.stderr, "id: "+worldAppID) {
		t.Errorf("stderr does not give the id:\n%s", run.stderr)
	}
}

func writeYAML(t *testing.T, dir, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "runos.yaml"), []byte(content), 0o600); err != nil {
		t.Error(err)
	}
}
