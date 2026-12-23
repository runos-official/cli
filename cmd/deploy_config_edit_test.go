package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// FCR 1164: a deploy wrote runos.yaml from the values that it had read at its start, so what the user
// saved while it ran was lost. The file can also be for another app by then, so no id goes into it: the
// user is told the id and where it belongs.
func TestAnEditOfTheYAMLDuringTheDeployStays(t *testing.T) {
	const note, more = "# written while the deploy ran\n", "replicas: 7\n"
	const putID, notHere, again = "has no id. Put `id: " + worldAppID + "` into it", "do not put this id into it", "Run runos deploy again"
	newApp := strings.Replace(dryRunYAML, "id: "+worldAppID+"\n", "", 1)
	otherApp := strings.Replace(newApp, "app: demo", "app: shop", 1)
	for _, row := range []struct {
		name, before, edit, advice string
	}{
		{"an app that exists", dryRunYAML, dryRunYAML, again},
		{"an app that exists, with a new name", dryRunYAML, strings.Replace(dryRunYAML, "app: demo", "app: shop", 1), again},
		{"a new app", newApp, newApp, putID},
		{"an id that is empty", newApp, newApp + "id:\n", putID},
		{"an id that is null", newApp, newApp + "id: null\n", putID},
		{"another app with an id", dryRunYAML, strings.Replace(dryRunYAML, worldAppID, "other", 1), notHere},
		{"another app without an id", dryRunYAML, otherApp, notHere},
		{"another new app", newApp, otherApp, notHere},
		{"another cluster", newApp, strings.Replace(newApp, "cid: k1", "cid: k2", 1), notHere},
		{"another account", newApp, strings.Replace(newApp, "aid: acc1", "aid: acc2", 1), notHere},
		{"a second document", newApp, newApp + "---\napp: shop\n", putID},
	} {
		t.Run(row.name, func(t *testing.T) {
			edit := note + more + row.edit
			w := newStateWorld(t)
			w.onPrepare = func(dir string) { writeYAML(t, dir, edit) }
			run := runDeployInWorldWith(t, w, row.before, nil, map[string]string{"force": "true"})
			if run.err != nil {
				t.Fatalf("deploy: %v\n%s", run.err, run.stderr)
			}
			if raw, _ := os.ReadFile(filepath.Join(run.dir, "runos.yaml")); string(raw) != edit {
				t.Errorf("the deploy changed the file:\n%s", raw)
			}
			for _, text := range []string{"runos.yaml changed while this deploy ran", row.advice} {
				if n := strings.Count(run.stderr, text); n != 1 {
					t.Errorf("%q stands %d times on stderr, want 1:\n%s", text, n, run.stderr)
				}
			}
			if row.advice != again && !strings.Contains(run.stderr, `for the app "demo" in the cluster k1, and its id is `+worldAppID) {
				t.Errorf("stderr does not say which app the id belongs to:\n%s", run.stderr)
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
