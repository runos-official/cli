package cmd

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/deploy"
)

// The user's files of the FCR 1164 tests: a commented plain env file from
// which the user deleted FEATURE_X, which the server still holds.
var (
	commentedEnvName = deploy.DefaultEnvFilename("k1", worldAppID)
	commentedEnv     = map[string]string{commentedEnvName: "# keep this comment\nLOG_LEVEL=debug\n"}
)

const commentedYAML = "# my notes\n" + dryRunYAML

// FCR 1164: the sync before a deploy rewrote runos.yaml and the env files,
// and a refusal that came after it left them changed.
func TestARefusedDeployLeavesTheLocalFilesUntouched(t *testing.T) {
	rows := []struct {
		name    string
		yaml    string
		extra   map[string]string
		refused bool
		want    string
	}{
		{"the server refuses the preparation", commentedYAML, commentedEnv, true, "failed to prepare deployment"},
		{"a local check refuses", commentedYAML + "dockerfile: ../outside/Dockerfile\n", commentedEnv, false, "invalid dockerfile"},
		{"a fresh checkout has no env file", commentedYAML, nil, true, "failed to prepare deployment"},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			w := newStateWorld(t)
			if row.refused {
				w.refusedBody = []byte(`{"error":"refused by the fake"}`)
			}
			run := runDeployInWorldWith(t, w, row.yaml, row.extra, map[string]string{"force": "true"})
			if run.err == nil || !strings.Contains(run.err.Error(), row.want) {
				t.Fatalf("err = %v, want one that contains %q", run.err, row.want)
			}
			if !reflect.DeepEqual(run.before, run.after) {
				t.Errorf("a refused deploy changed the directory:\nbefore %v\nafter  %v", run.before, run.after)
			}
		})
	}
}

// An accepted deploy still writes the merged env file and runos.yaml.
func TestAnAcceptedDeployWritesTheMergedEnvFile(t *testing.T) {
	w := newStateWorld(t)
	run := runDeployInWorldWith(t, w, commentedYAML, commentedEnv, map[string]string{"force": "true"})
	if run.err != nil {
		t.Fatalf("deploy: %v", run.err)
	}
	got, err := deploy.LoadEnvFile(filepath.Join(run.dir, commentedEnvName))
	if err != nil {
		t.Fatal(err)
	}
	if want := (map[string]string{"LOG_LEVEL": "debug", "FEATURE_X": "on"}); !reflect.DeepEqual(got, want) {
		t.Errorf("env file = %v, want %v", got, want)
	}
	if run.before["runos.yaml"] == run.after["runos.yaml"] {
		t.Errorf("runos.yaml did not get the ids of the accepted deploy")
	}
}

// The write waits for the server, and the question of the deploy waits for
// the user. An env file that the user saves in that time must stay.
func TestAnEditDuringTheDeployStays(t *testing.T) {
	const edit = "# edited\nLOG_LEVEL=error\nMINE=1\n"
	for name, before := range map[string]map[string]string{"the file existed": commentedEnv, "the file is new": nil} {
		t.Run(name, func(t *testing.T) {
			w := newStateWorld(t)
			w.onPrepare = func(dir string) {
				if err := os.WriteFile(filepath.Join(dir, commentedEnvName), []byte(edit), 0o600); err != nil {
					t.Error(err)
				}
			}
			run := runDeployInWorldWith(t, w, commentedYAML, before, map[string]string{"force": "true"})
			if run.err != nil {
				t.Fatalf("deploy: %v", run.err)
			}
			got, err := deploy.LoadEnvFile(filepath.Join(run.dir, commentedEnvName))
			if err != nil || got["LOG_LEVEL"] != "error" || got["MINE"] != "1" {
				t.Errorf("the edit is lost: %v, %v", got, err)
			}
			if !strings.Contains(run.stderr, commentedEnvName+" changed while this deploy ran") {
				t.Errorf("stderr does not name the file:\n%s", run.stderr)
			}
		})
	}
}

// The reported refusal: the user moved a name to requires.db.env and
// deleted it from the plain file. The server's plain copy came back into
// the file, and the claimed-names check then refused the deploy for it.
func TestTheServersPlainCopyOfAClaimedNameStaysOut(t *testing.T) {
	yaml := strings.Replace(commentedYAML, "    type: postgresql\n", "    type: postgresql\n    env:\n      uri: DATABASE_URL\n", 1)

	t.Run("the server's copy", func(t *testing.T) {
		w := newStateWorld(t)
		w.envVars = map[string]string{"LOG_LEVEL": "info", "DATABASE_URL": "stale"}
		run := runDeployInWorldWith(t, w, yaml, commentedEnv, map[string]string{"force": "true"})
		if run.err != nil {
			t.Fatalf("deploy: %v", run.err)
		}
		if run.before[commentedEnvName] != run.after[commentedEnvName] {
			b, _ := os.ReadFile(filepath.Join(run.dir, commentedEnvName))
			t.Errorf("the plain env file was rewritten: %q", b)
		}
	})
	t.Run("the user's own copy is still refused", func(t *testing.T) {
		w := newStateWorld(t)
		// The database was never linked, so the secret file does not hold
		// the name too: that conflict has a refusal of its own.
		w.secretEnvVars = map[string]string{"API_TOKEN": "server-token"}
		w.injectedKeys = nil
		mine := map[string]string{commentedEnvName: "DATABASE_URL=mine\n"}
		run := runDeployInWorldWith(t, w, yaml, mine, map[string]string{"force": "true"})
		if run.err == nil || !strings.Contains(run.err.Error(), "contains platform-claimed names: DATABASE_URL") {
			t.Errorf("err = %v, want the claimed-names refusal", run.err)
		}
	})
}

// Nothing in the help said that a deploy writes local files.
func TestDeployHelpSaysWhichLocalFilesItWrites(t *testing.T) {
	for _, want := range []string{"changes none of your files", "comments in them are not kept", "comments and the order of its keys are not kept"} {
		// The help breaks its lines inside a sentence.
		if !strings.Contains(strings.Join(strings.Fields(deployCmd.Long), " "), want) {
			t.Errorf("the deploy help does not say %q", want)
		}
	}
}
