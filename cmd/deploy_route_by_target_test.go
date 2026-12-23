package cmd

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// retiredModeWords are the words no CLI help, error, hint or notice may
// print after story 491 (criterion 3).
var retiredModeWords = []string{"scoped mode", "--scoped", "RUNOS_SCOPED"}

// assertNoRetiredModeText fails when s names the retired mode.
func assertNoRetiredModeText(t *testing.T, where, s string) {
	t.Helper()
	lower := strings.ToLower(s)
	for _, word := range retiredModeWords {
		if strings.Contains(lower, strings.ToLower(word)) {
			t.Errorf("%s names the retired mode (%q):\n%s", where, word, s)
		}
	}
}

// retiredFlagModes are the three ways to run a command for the matrix:
// as is, with the retired flag, and with the retired variable.
var retiredFlagModes = []string{"plain", "flag", "env"}

// applyRetiredFlagMode sets the retired flag or variable for mode. The
// variable is unset for the other modes, so a developer's shell cannot
// leak into a row.
func applyRetiredFlagMode(t *testing.T, flags map[string]string, mode string) {
	t.Helper()
	t.Setenv("RUNOS_SCOPED", "")
	os.Unsetenv("RUNOS_SCOPED")
	switch mode {
	case "flag":
		flags["scoped"] = "true"
	case "env":
		t.Setenv("RUNOS_SCOPED", "1")
	}
}

// matrixRun is what one deploy sent and printed.
type matrixRun struct {
	requests []string
	out      string
}

// runMatrixDeploy runs one deploy against w from a fresh directory that
// holds yaml (empty: no yaml, for an --app run).
func runMatrixDeploy(t *testing.T, w *stateWorld, yaml string, flags map[string]string) matrixRun {
	t.Helper()
	srv := w.serve()
	setupDeployTestEnv(t, srv.URL)
	dir := t.TempDir()
	if yaml != "" {
		yamlPath := writeDeployFixture(t, yaml)
		dir = filepath.Dir(yamlPath)
		flags["config"] = yamlPath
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
	errText := "<nil>"
	if runErr != nil {
		errText = runErr.Error()
	}
	var kept []string
	for _, line := range strings.SplitAfter(stderr, "\n") {
		if !strings.HasPrefix(line, "Warning: API URL uses non-HTTPS scheme") {
			kept = append(kept, line)
		}
	}
	out := "== error ==\n" + errText + "\n== stdout ==\n" + stdout + "== stderr ==\n" + strings.Join(kept, "")
	out = strings.ReplaceAll(out, dir, "<DIR>")
	out = strings.ReplaceAll(out, srv.URL, "<URL>")
	return matrixRun{requests: w.requests(), out: normaliseArchiveSize(out)}
}

const (
	appScopedPrepare = "POST /acc1/k1/apps/" + worldAppID + "/prepare-cli-deployment"
	broadPrepare     = "POST /acc1/k1/prepare-cli-deployment"
	vcsDeployRoute   = "POST /acc1/k1/apps/" + worldAppID + "/deploy"
)

var commitSHA = strings.Repeat("a", 40)

// dispatchCell is one target of the story 491 dispatch matrix.
type dispatchCell struct {
	name      string
	vcs       bool
	yaml      string
	flags     map[string]string
	wantRoute string // the one deploy route the target selects; "" for none
	wantErr   string // the local refusal of a target that selects no route
}

var dispatchCells = []dispatchCell{
	{
		name: "upload, app id known", yaml: "app: demo\nid: " + worldAppID + "\ndeployType: cli\nport: 3000\n",
		flags: map[string]string{"cid": "k1"}, wantRoute: appScopedPrepare,
	},
	{
		name: "upload, app id known, deployType from deploy-state", yaml: "app: demo\nid: " + worldAppID + "\nport: 3000\n",
		flags: map[string]string{"cid": "k1"}, wantRoute: appScopedPrepare,
	},
	{
		name:  "upload, app id known, requires entry without an id",
		yaml:  "app: demo\nid: " + worldAppID + "\ndeployType: cli\nport: 3000\nrequires:\n  db:\n    type: postgresql\n",
		flags: map[string]string{"cid": "k1"}, wantRoute: appScopedPrepare,
	},
	{
		name: "upload, app id unknown", yaml: "app: demo\nport: 3000\n",
		flags: map[string]string{"cid": "k1"}, wantRoute: broadPrepare,
	},
	{
		name: "VCS, app id known by --app", vcs: true,
		flags: map[string]string{"cid": "k1", "app": worldAppID, "sha": commitSHA}, wantRoute: vcsDeployRoute,
	},
	{
		name: "VCS, app id known by yaml", vcs: true, yaml: "app: demo\nid: " + worldAppID + "\ndeployType: vcs\nport: 3000\n",
		flags: map[string]string{"cid": "k1", "sha": commitSHA}, wantRoute: vcsDeployRoute,
	},
	{
		// FCR 2909: refused before the request, whose path would have an
		// empty app id.
		name: "VCS, app id unknown", vcs: true, yaml: "app: demo\ndeployType: vcs\nport: 3000\n",
		flags: map[string]string{"cid": "k1", "sha": commitSHA}, wantErr: "a VCS deploy needs the app id",
	},
}

// TestDeployDispatchMatrix is story 491 test 1 (criterion 2) and the
// error half of test 2 (criterion 3): the target alone selects the
// route, and the retired flag and variable change neither the requests
// nor one byte of output. No row prompts: go test runs without a
// terminal on stdin, which is test 8 for the matrix.
func TestDeployDispatchMatrix(t *testing.T) {
	for _, cell := range dispatchCells {
		t.Run(cell.name, func(t *testing.T) {
			runs := map[string]matrixRun{}
			for _, mode := range retiredFlagModes {
				t.Run(mode, func(t *testing.T) {
					w := newStateWorld(t)
					if cell.vcs {
						w.app["deployType"] = "vcs"
					}
					flags := map[string]string{"yes": "true", "force": "true"}
					for k, v := range cell.flags {
						flags[k] = v
					}
					applyRetiredFlagMode(t, flags, mode)
					run := runMatrixDeploy(t, w, cell.yaml, flags)
					runs[mode] = run
					assertNoRetiredModeText(t, "deploy output", run.out)

					var deployRoutes []string
					for _, r := range run.requests {
						if strings.Contains(r, "prepare-cli-deployment") || strings.Contains(r, "prepareCliDeployment") || strings.HasSuffix(r, "/deploy") {
							deployRoutes = append(deployRoutes, r)
						}
					}
					if cell.wantErr != "" {
						if len(deployRoutes) != 0 || !strings.Contains(run.out, cell.wantErr) {
							t.Errorf("deploy routes = %v, want none and the refusal %q:\n%s", deployRoutes, cell.wantErr, run.out)
						}
						return
					}
					if len(deployRoutes) != 1 || deployRoutes[0] != cell.wantRoute {
						t.Errorf("deploy routes = %v, want exactly [%s]", deployRoutes, cell.wantRoute)
					}
				})
			}
			plain := runs["plain"]
			for _, mode := range []string{"flag", "env"} {
				got, ok := runs[mode]
				if !ok {
					continue
				}
				if strings.Join(got.requests, "\n") != strings.Join(plain.requests, "\n") {
					t.Errorf("%s: requests differ from a plain run\n--- %s ---\n%s\n--- plain ---\n%s", mode, mode,
						strings.Join(got.requests, "\n"), strings.Join(plain.requests, "\n"))
				}
				if got.out != plain.out {
					t.Errorf("%s: output differs from a plain run\n--- %s ---\n%s\n--- plain ---\n%s", mode, mode, got.out, plain.out)
				}
			}
		})
	}
}

// TestDeployPrepareRefusalIsFinal is story 491 test 3 (criterion 4): a
// refusal from the route the target selected returns to the caller, and
// the other preparation route receives no request.
func TestDeployPrepareRefusalIsFinal(t *testing.T) {
	targets := []struct {
		name, yaml, want, other string
	}{
		{"app-scoped refusal", "app: demo\nid: " + worldAppID + "\ndeployType: cli\nport: 3000\n", appScopedPrepare, broadPrepare},
		{"broad refusal", "app: demo\nport: 3000\n", broadPrepare, appScopedPrepare},
	}
	for _, target := range targets {
		for _, status := range []int{401, 403, 404, 503} {
			t.Run(target.name+" "+strconv.Itoa(status), func(t *testing.T) {
				w := newStateWorld(t)
				w.status[routePrepare] = status
				flags := map[string]string{"cid": "k1", "yes": "true", "force": "true"}
				applyRetiredFlagMode(t, flags, "plain")
				run := runMatrixDeploy(t, w, target.yaml, flags)
				n := 0
				for _, r := range run.requests {
					if r == target.other {
						t.Errorf("the other preparation route was called after the refusal: %v", run.requests)
					}
					if r == target.want {
						n++
					}
					if r == "POST /upload" || strings.HasPrefix(r, "GET /jobs/") {
						t.Errorf("the deploy went on after the refusal: %v", run.requests)
					}
				}
				if n != 1 {
					t.Errorf("%s requests = %d, want 1: %v", target.want, n, run.requests)
				}
				if !strings.Contains(run.out, "failed to prepare deployment") || !strings.Contains(run.out, strconv.Itoa(status)) {
					t.Errorf("the refusal did not reach the caller:\n%s", run.out)
				}
				assertNoRetiredModeText(t, "refusal output", run.out)
			})
		}
	}
}

// TestRetiredScopedFlag_HiddenAndAccepted is the help half of story 491
// test 2 (criterion 3): the three commands still accept --scoped, and no
// help text names it or the retired variable.
func TestRetiredScopedFlag_HiddenAndAccepted(t *testing.T) {
	for _, c := range []struct {
		name string
		help func() string
		flag func() bool
	}{
		{"deploy", func() string { return deployCmd.UsageString() + deployCmd.Long }, func() bool { return deployCmd.Flags().Lookup("scoped") != nil }},
		{"follow", func() string { return followCmd.UsageString() + followCmd.Long }, func() bool { return followCmd.Flags().Lookup("scoped") != nil }},
		{"jobs follow", func() string { return jobsFollowCmd.UsageString() + jobsFollowCmd.Long }, func() bool { return jobsFollowCmd.Flags().Lookup("scoped") != nil }},
	} {
		t.Run(c.name, func(t *testing.T) {
			if !c.flag() {
				t.Fatal("--scoped is no longer accepted; scripts that pass it would fail")
			}
			help := c.help()
			assertNoRetiredModeText(t, c.name+" help", help)
			if strings.Contains(help, "scoped") {
				t.Errorf("%s help still lists the retired flag:\n%s", c.name, help)
			}
		})
	}
}

// TestMatrixOutputIgnoresArchiveSize: the tarball carries file times, so
// two runs a second apart compress to sizes one byte apart (release gate of
// v1.27.0-rc.1: 146 against 145). The size says nothing about the retired
// flag, so the matrix compares output with the size masked.
func TestMatrixOutputIgnoresArchiveSize(t *testing.T) {
	a := normaliseArchiveSize("Creating archive...\nArchive size: 146 bytes\nUploading archive...\n")
	b := normaliseArchiveSize("Creating archive...\nArchive size: 145 bytes\nUploading archive...\n")
	if a != b {
		t.Fatalf("outputs that differ only in archive size compare unequal:\n%s\n---\n%s", a, b)
	}
	if !strings.Contains(a, "Archive size: <SIZE> bytes") {
		t.Fatalf("archive size line not masked: %q", a)
	}
}
