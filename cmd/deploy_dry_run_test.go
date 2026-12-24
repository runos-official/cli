package cmd

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/deploy"
)

// contractCFixture reads one contract C fixture of the deploy package.
func contractCFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "internal", "deploy", "testdata", "contract_c", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return b
}

// dryRunWorld is the golden world with the dry run supported and the
// decide-only answer set to the fixture name ("" leaves it unset).
func dryRunWorld(t *testing.T, decide string) *stateWorld {
	w := newStateWorld(t)
	w.capabilities = map[string]any{"decideOnly": true, "envPreserved": false}
	if decide != "" {
		w.decideBody = contractCFixture(t, decide)
	}
	return w
}

// dryRunYAML names the world's app with no local env files, so a real
// deploy's pre-deploy sync writes both env files and fills the
// requires id; the dry run must build the same body without writing.
const dryRunYAML = "app: demo\nid: " + worldAppID + "\ncid: k1\naid: acc1\ndeployType: cli\nport: 3000\nrequires:\n  db:\n    type: postgresql\n"

type worldDeployRun struct {
	err            error
	stdout, stderr string
	dir            string
	tarballs       int
	silenced       bool // cobra does not print err
	before, after  map[string]string
}

// runDeployInWorld runs one deploy against w from a fresh directory with
// yaml, counting archive creations and snapshotting the directory.
func runDeployInWorld(t *testing.T, w *stateWorld, yaml string, flags map[string]string) worldDeployRun {
	t.Helper()
	return runDeployInWorldWith(t, w, yaml, nil, flags)
}

// runDeployInWorldWith is runDeployInWorld with extra files written
// into the directory first, by path relative to it.
func runDeployInWorldWith(t *testing.T, w *stateWorld, yaml string, extra map[string]string, flags map[string]string) worldDeployRun {
	t.Helper()
	srv := w.serve()
	setupDeployTestEnv(t, srv.URL)
	t.Setenv("RUNOS_SCOPED", "")
	os.Unsetenv("RUNOS_SCOPED")
	yamlPath := writeDeployFixture(t, yaml)
	run := worldDeployRun{dir: filepath.Dir(yamlPath)}
	w.dir = run.dir
	for name, content := range extra {
		if err := os.WriteFile(filepath.Join(run.dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	orig := createDeployTarball
	createDeployTarball = func(root string) (*bytes.Buffer, error) {
		run.tarballs++
		return orig(root)
	}
	t.Cleanup(func() { createDeployTarball = orig })

	c := newDeployTestCmd()
	if err := c.Flags().Set("config", yamlPath); err != nil {
		t.Fatal(err)
	}
	for k, v := range flags {
		if err := c.Flags().Set(k, v); err != nil {
			t.Fatalf("set --%s: %v", k, err)
		}
	}
	run.before = snapshotDir(t, run.dir)
	run.stderr = captureStderr(t, func() {
		run.stdout = captureStdout(t, func() { run.err = runDeploy(c, nil) })
	})
	run.after = snapshotDir(t, run.dir)
	run.silenced = c.SilenceErrors
	return run
}

// snapshotDir maps every file under dir to its size, mode and hash.
func snapshotDir(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		sum := sha256.Sum256(b)
		rel, _ := filepath.Rel(dir, p)
		out[rel] = info.Mode().String() + " " + hex.EncodeToString(sum[:])
		return nil
	})
	if err != nil {
		t.Fatalf("snapshot %s: %v", dir, err)
	}
	return out
}

func exitCodeOf(err error) int {
	if err == nil {
		return 0
	}
	var ec interface{ ExitCode() int }
	if errors.As(err, &ec) {
		return ec.ExitCode()
	}
	return 1
}

func decodeJSONObject(t *testing.T, s string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatalf("not one JSON document: %v\n%s", err, s)
	}
	return m
}

// Test 1 (criterion 1): the dry run sends the real deploy's body plus
// decideOnly true, and makes no upload, no archive and no local write.
func TestDryRunSendsTheRealBodyAndWritesNothing(t *testing.T) {
	flags := map[string]string{"yes": "true", "force": "true"}

	real := newStateWorld(t)
	realRun := runDeployInWorld(t, real, dryRunYAML, flags)
	if realRun.err != nil {
		t.Fatalf("the real deploy failed: %v\n%s", realRun.err, realRun.stderr)
	}
	if reflect.DeepEqual(realRun.before, realRun.after) {
		t.Fatal("the real deploy wrote no local file; the fixture does not exercise the pre-deploy sync")
	}

	dry := dryRunWorld(t, "decide_permit.json")
	dryFlags := map[string]string{"dry-run": "true", "force": "true"}
	dryRun := runDeployInWorld(t, dry, dryRunYAML, dryFlags)
	if dryRun.err != nil {
		t.Fatalf("the dry run failed: %v\n%s", dryRun.err, dryRun.stderr)
	}

	if len(real.prepareBodies) != 1 || len(dry.prepareBodies) != 1 {
		t.Fatalf("preparation requests: real %d, dry %d; want 1 each", len(real.prepareBodies), len(dry.prepareBodies))
	}
	realBody := decodeJSONObject(t, real.prepareBodies[0])
	dryBody := decodeJSONObject(t, dry.prepareBodies[0])
	if dryBody["decideOnly"] != true {
		t.Errorf("the dry-run body has decideOnly = %v, want true", dryBody["decideOnly"])
	}
	delete(dryBody, "decideOnly")
	if !reflect.DeepEqual(realBody, dryBody) {
		t.Errorf("the dry-run body differs from the real body beyond decideOnly:\n real %s\n dry  %s", real.prepareBodies[0], dry.prepareBodies[0])
	}
	for _, k := range []string{"customEnvVars", "customSecretEnvVars", "secretEnv", "env"} {
		if _, ok := realBody[k]; !ok {
			t.Errorf("the real body lacks %s; the fixture does not exercise the synced env", k)
		}
	}

	if n := dry.count(routeUpload); n != 0 {
		t.Errorf("the dry run made %d upload requests", n)
	}
	if dryRun.tarballs != 0 {
		t.Errorf("the dry run created %d archives", dryRun.tarballs)
	}
	if !reflect.DeepEqual(dryRun.before, dryRun.after) {
		t.Errorf("the dry run changed the directory:\n before %v\n after  %v", dryRun.before, dryRun.after)
	}
	if realRun.tarballs != 1 || real.count(routeUpload) != 1 {
		t.Errorf("the real deploy made %d archives and %d uploads, want 1 and 1", realRun.tarballs, real.count(routeUpload))
	}
}

// Finding 1862: the dry run reads every preparation input through the
// same store as the real deploy, so a secret file that is also a synced
// env file, or runos.yaml itself, carries the same bytes, and a write the
// disk refuses stops both modes before the preparation.
func TestDryRunMatchesTheRealDeployForSharedFiles(t *testing.T) {
	const base = "app: demo\nid: " + worldAppID + "\ncid: k1\naid: acc1\ndeployType: cli\nport: 3000\n"
	rows := []struct {
		name  string
		yaml  string
		extra map[string]string
		// wantErr is "" when both modes send one preparation; otherwise
		// both stop before it with an error naming wantErr.
		wantErr string
	}{
		{
			name:  "secret file is the synced plain env file",
			yaml:  base + "env: vars.env\nsecretFiles:\n  - filename: vars\n    mountPath: /etc/vars\n    local: vars.env\n",
			extra: map[string]string{"vars.env": "LOG_LEVEL=debug\n"},
		},
		{
			name:  "secret file is the synced secret env file",
			yaml:  base + "secretEnv: secrets.env\nsecretFiles:\n  - filename: secrets\n    mountPath: /etc/secrets\n    local: secrets.env\n",
			extra: map[string]string{"secrets.env": "API_TOKEN=local\n"},
		},
		{
			name: "secret file is runos.yaml",
			yaml: base + "secretFiles:\n  - filename: manifest\n    mountPath: /etc/manifest\n    local: runos.yaml\n",
		},
		{
			name:    "explicit env file under a missing directory",
			yaml:    base + "env: defaults/vars.env\n",
			wantErr: "env:",
		},
		{
			name:    "one absent path is the env file and the Dockerfile (FCR 2925)",
			yaml:    base + "env: both\ndockerfile: both\n",
			wantErr: "invalid dockerfile",
		},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			real := newStateWorld(t)
			realRun := runDeployInWorldWith(t, real, row.yaml, row.extra, map[string]string{"yes": "true", "force": "true"})
			dry := dryRunWorld(t, "decide_permit.json")
			dryRun := runDeployInWorldWith(t, dry, row.yaml, row.extra, map[string]string{"dry-run": "true", "force": "true"})

			if row.wantErr != "" {
				for mode, run := range map[string]worldDeployRun{"real": realRun, "dry": dryRun} {
					if run.err == nil || !strings.Contains(run.err.Error(), row.wantErr) {
						t.Errorf("%s: err = %v, want a refusal naming %q", mode, run.err, row.wantErr)
					}
				}
				if real.count(routePrepare) != 0 || dry.count(routePrepare) != 0 {
					t.Errorf("preparations: real %d, dry %d; want 0 each", real.count(routePrepare), dry.count(routePrepare))
				}
				if !reflect.DeepEqual(dryRun.before, dryRun.after) {
					t.Errorf("the dry run changed the directory")
				}
				return
			}
			if realRun.err != nil || dryRun.err != nil {
				t.Fatalf("real err %v, dry err %v", realRun.err, dryRun.err)
			}
			if len(real.prepareBodies) != 1 || len(dry.prepareBodies) != 1 {
				t.Fatalf("preparations: real %d, dry %d; want 1 each", len(real.prepareBodies), len(dry.prepareBodies))
			}
			realBody := decodeJSONObject(t, real.prepareBodies[0])
			dryBody := decodeJSONObject(t, dry.prepareBodies[0])
			delete(dryBody, "decideOnly")
			if !reflect.DeepEqual(realBody, dryBody) {
				t.Errorf("bodies differ:\n real %s\n dry  %s", real.prepareBodies[0], dry.prepareBodies[0])
			}
			if _, ok := realBody["secretFiles"]; !ok {
				t.Errorf("the real body has no secretFiles; the row does not exercise the secret file read")
			}
			if !reflect.DeepEqual(dryRun.before, dryRun.after) {
				t.Errorf("the dry run changed the directory:\n before %v\n after  %v", dryRun.before, dryRun.after)
			}
		})
	}
}

// Test 2 (criterion 2): the exit code follows the decision, and --json
// prints one document with the server's decision and changes.
func TestDryRunExitCodesAndJSON(t *testing.T) {
	rows := []struct {
		name     string
		decide   string
		prepare  int
		wantCode int
	}{
		{"permit", "decide_permit.json", 0, 0},
		{"refuse", "decide_refuse.json", 0, 2},
		{"server error", "", 500, 1},
	}
	for _, row := range rows {
		for _, jsonOut := range []bool{false, true} {
			name := row.name
			if jsonOut {
				name += "/json"
			}
			t.Run(name, func(t *testing.T) {
				w := dryRunWorld(t, row.decide)
				if row.prepare != 0 {
					w.status[routePrepare] = row.prepare
				}
				flags := map[string]string{"dry-run": "true", "force": "true"}
				if jsonOut {
					flags["json"] = "true"
				}
				run := runDeployInWorld(t, w, dryRunYAML, flags)
				if got := exitCodeOf(run.err); got != row.wantCode {
					t.Errorf("exit code = %d, want %d (err: %v)", got, row.wantCode, run.err)
				}
				if w.count(routeUpload) != 0 || run.tarballs != 0 {
					t.Errorf("the dry run uploaded or archived")
				}
				if !jsonOut {
					return
				}
				doc := decodeJSONObject(t, run.stdout)
				if row.decide == "" {
					if doc["error"] == nil || doc["statusCode"] != float64(500) {
						t.Errorf("the error document = %v, want error and statusCode 500", doc)
					}
					return
				}
				want := decodeJSONObject(t, string(contractCFixture(t, row.decide)))
				if !reflect.DeepEqual(doc["decision"], want["decision"]) || !reflect.DeepEqual(doc["changes"], want["changes"]) {
					t.Errorf("--json = %v, want the server's decision and changes %v", doc, want)
				}
				if !reflect.DeepEqual(doc, want) {
					t.Errorf("--json is not the server's document as sent:\n got %v\nwant %v", doc, want)
				}
			})
		}
	}
}

// Test 3 (criterion 3): the text of a refused dry run lists both
// refusals, each with its Console label and action id.
func TestDryRunRefusalListsEveryRefusedChange(t *testing.T) {
	w := dryRunWorld(t, "decide_refuse.json")
	run := runDeployInWorld(t, w, dryRunYAML, map[string]string{"dry-run": "true", "force": "true"})
	for _, want := range []string{
		"cache", `"Link services"`, "apps.services.link",
		"queue", `"Create dependent services"`, "apps.services.create",
		"runos access grants create", "Decision: refuse",
		"The agent capability was not checked.",
	} {
		if !strings.Contains(run.stdout, want) {
			t.Errorf("the dry-run output lacks %q:\n%s", want, run.stdout)
		}
	}
}

// Test 4 (criterion 4): a real deploy that receives 403
// deploy.changes_refused prints the same list, uploads nothing, and
// exits non-zero; --json keeps code and changes.
func TestRealDeployChangesRefused(t *testing.T) {
	fixture := contractCFixture(t, "prepare_changes_refused.json")
	for _, jsonOut := range []bool{false, true} {
		t.Run(map[bool]string{false: "text", true: "json"}[jsonOut], func(t *testing.T) {
			w := newStateWorld(t)
			w.refusedBody = fixture
			flags := map[string]string{"yes": "true", "force": "true"}
			if jsonOut {
				flags["json"] = "true"
			}
			run := runDeployInWorld(t, w, dryRunYAML, flags)
			if exitCodeOf(run.err) == 0 {
				t.Fatal("the refused deploy exited 0")
			}
			if w.count(routeUpload) != 0 || run.tarballs != 0 {
				t.Errorf("the refused deploy uploaded (%d) or archived (%d)", w.count(routeUpload), run.tarballs)
			}
			if !jsonOut {
				var list bytes.Buffer
				var body struct {
					Changes []deploy.Change `json:"changes"`
				}
				if err := json.Unmarshal(fixture, &body); err != nil {
					t.Fatal(err)
				}
				deploy.WriteRefusedChanges(&list, body.Changes)
				if !strings.Contains(run.err.Error(), strings.TrimRight(list.String(), "\n")) {
					t.Errorf("the refusal text is not the shared list:\n%s", run.err.Error())
				}
				return
			}
			doc := decodeJSONObject(t, run.stdout)
			want := decodeJSONObject(t, string(fixture))
			if doc["code"] != "deploy.changes_refused" || !reflect.DeepEqual(doc["changes"], want["changes"]) {
				t.Errorf("--json = %v, want code deploy.changes_refused and the server's changes", doc)
			}
			if doc["statusCode"] != float64(403) {
				t.Errorf("--json statusCode = %v, want 403", doc["statusCode"])
			}
		})
	}
}

// Test 5 (criteria 5 and 7): the shapes that have no dry run refuse
// locally and send nothing.
func TestDryRunLocalRefusals(t *testing.T) {
	rows := []struct {
		name  string
		yaml  string
		flags map[string]string
		want  string
	}{
		{"no app id", "app: demo\ncid: k1\nport: 3000\n", nil, "new app"},
		{"VCS by --app", "app: demo\ncid: k1\nport: 3000\n", map[string]string{"app": worldAppID, "cid": "k1"}, "VCS deploy has no dry run"},
		{"VCS by --sha", dryRunYAML, map[string]string{"sha": commitSHA}, "VCS deploy has no dry run"},
		{"VCS by --allow-dirty", dryRunYAML, map[string]string{"allow-dirty": "true"}, "VCS deploy has no dry run"},
		{"VCS by deployType", "app: demo\nid: " + worldAppID + "\ncid: k1\ndeployType: vcs\nport: 3000\n", nil, "VCS deploy has no dry run"},
		{"with --follow", dryRunYAML, map[string]string{"follow": "true"}, "--follow"},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			w := dryRunWorld(t, "decide_permit.json")
			flags := map[string]string{"dry-run": "true", "force": "true"}
			for k, v := range row.flags {
				flags[k] = v
			}
			run := runDeployInWorld(t, w, row.yaml, flags)
			if run.err == nil || !strings.Contains(run.err.Error(), row.want) {
				t.Errorf("err = %v, want a refusal naming %q", run.err, row.want)
			}
			if reqs := w.requests(); len(reqs) != 0 {
				t.Errorf("the local refusal sent requests: %v", reqs)
			}
		})
	}

	t.Run("VCS by the server's deployType", func(t *testing.T) {
		w := dryRunWorld(t, "decide_permit.json")
		w.app["deployType"] = "vcs"
		yaml := "app: demo\nid: " + worldAppID + "\ncid: k1\nport: 3000\n"
		run := runDeployInWorld(t, w, yaml, map[string]string{"dry-run": "true", "force": "true"})
		if run.err == nil || !strings.Contains(run.err.Error(), "VCS deploy has no dry run") {
			t.Errorf("err = %v, want the VCS refusal", run.err)
		}
		if n := w.count(routePrepare) + w.count(routeVCSDeploy); n != 0 {
			t.Errorf("the refusal sent %d deploy requests: %v", n, w.requests())
		}
	})
}

// Test 9 (ruling on question 453): without the decideOnly capability
// the dry run refuses before the preparation route.
func TestDryRunNeedsTheDecideOnlyCapability(t *testing.T) {
	rows := []struct {
		name  string
		setup func(w *stateWorld)
	}{
		{"decideOnly false", func(w *stateWorld) { w.capabilities = map[string]any{"decideOnly": false, "envPreserved": true} }},
		{"capabilities absent", func(w *stateWorld) { w.capabilities = nil }},
		{"decideOnly absent", func(w *stateWorld) { w.capabilities = map[string]any{"envPreserved": true} }},
		{"deploy-state 404", func(w *stateWorld) { w.stateStatus = 404 }},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			w := dryRunWorld(t, "decide_permit.json")
			row.setup(w)
			run := runDeployInWorld(t, w, dryRunYAML, map[string]string{"dry-run": "true", "force": "true"})
			if got := exitCodeOf(run.err); got != 1 {
				t.Errorf("exit code = %d, want 1 (err: %v)", got, run.err)
			}
			if run.err == nil || !strings.Contains(run.err.Error(), "does not support a dry run") {
				t.Errorf("err = %v, want the unsupported-server refusal", run.err)
			}
			// FCR 2953: a 404 is also the answer for an app that is not there.
			if row.name == "deploy-state 404" && (run.err == nil || !strings.Contains(run.err.Error(), "no app "+worldAppID)) {
				t.Errorf("err = %v, want it to name the missing app", run.err)
			}
			if n := w.count(routePrepare); n != 0 {
				t.Errorf("the preparation route received %d requests", n)
			}
		})
	}

	t.Run("deploy-state 403 is an error, not a refusal", func(t *testing.T) {
		w := dryRunWorld(t, "decide_permit.json")
		w.stateStatus = 403
		run := runDeployInWorld(t, w, dryRunYAML, map[string]string{"dry-run": "true", "force": "true"})
		if exitCodeOf(run.err) != 1 || w.count(routePrepare) != 0 {
			t.Errorf("exit %d with %d preparation requests, want 1 and 0 (err: %v)", exitCodeOf(run.err), w.count(routePrepare), run.err)
		}
	})
}

// Test 8: an answer to a dry run that is a real preparation is an
// error, and nothing is uploaded.
func TestDryRunRefusesARealPreparationAnswer(t *testing.T) {
	w := dryRunWorld(t, "")
	run := runDeployInWorld(t, w, dryRunYAML, map[string]string{"dry-run": "true", "force": "true"})
	if exitCodeOf(run.err) != 1 || run.err == nil || !strings.Contains(run.err.Error(), "real preparation") {
		t.Errorf("err = %v (exit %d), want the real-preparation error with exit 1", run.err, exitCodeOf(run.err))
	}
	if w.count(routeUpload) != 0 || run.tarballs != 0 {
		t.Errorf("the dry run uploaded or archived after a real preparation answer")
	}
	if strings.Contains(run.stdout+run.stderr+run.err.Error(), "upload-tok") {
		t.Errorf("the output repeats the upload token")
	}
}

// Test 7 (criterion 7): help documents the flag, its exit codes and
// that VCS deploy has no dry run.
func TestDeployHelpDocumentsDryRun(t *testing.T) {
	if deployCmd.Flags().Lookup("dry-run") == nil {
		t.Fatal("runos deploy has no --dry-run flag")
	}
	help := deployCmd.Long + deployCmd.UsageString()
	for _, want := range []string{"--dry-run", "Exit codes", "0", "1", "2", "VCS deploy has no dry run"} {
		if !strings.Contains(help, want) {
			t.Errorf("deploy help lacks %q:\n%s", want, help)
		}
	}
}

// FCR 2925: the start of every command can write the command list of the CLI, also before a refusal.
func TestTheDryRunHelpStatesTheRealScopeOfNoWrite(t *testing.T) {
	text := strings.Join(strings.Fields(deployDryRunHelp), " ")
	if strings.Contains(text, "writes no local file") || !strings.Contains(text, "writes no file of your project") {
		t.Errorf("the help claims more than the dry run keeps:\n%s", deployDryRunHelp)
	}
}
