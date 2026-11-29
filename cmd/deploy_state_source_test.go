package cmd

import (
	"net/http"
	"os"
	"strings"
	"testing"
)

// assertNoPerReaderRoute fails for every per-reader route the fake saw.
func assertNoPerReaderRoute(t *testing.T, w *stateWorld) {
	t.Helper()
	for _, k := range perReaderRoutes {
		if n := w.count(k); n != 0 {
			t.Errorf("route %s was requested %d times; deploy-state serves it", k, n)
		}
	}
	if n := w.count(routeSecretEnvKeys); n != 0 {
		t.Errorf("GET .../secret-env-keys was requested %d times", n)
	}
}

// TestDeployStateGolden_DeployState is criterion 4 over the new path:
// the server refuses every per-reader route, serves the same state
// through deploy-state, and lets the credential read secret values. The
// person sees the bytes of the golden capture made before story 490.
func TestDeployStateGolden_DeployState(t *testing.T) {
	for _, sc := range goldenScenarios {
		t.Run(sc.name, func(t *testing.T) {
			w := newStateWorld(t)
			w.refusePerReaders(http.StatusForbidden)
			got := runWorldDeploy(t, w, sc).String()
			want, err := os.ReadFile(goldenPath(sc.name))
			if err != nil {
				t.Fatalf("read golden: %v", err)
			}
			if got != string(want) {
				t.Errorf("deploy-state output differs from %s\n--- got ---\n%s\n--- want ---\n%s", goldenPath(sc.name), got, want)
			}
			assertNoPerReaderRoute(t, w)
		})
	}
}

// TestDeployState_KeyWithOnlyTheDeployAction is criterion 2: a key that
// may read neither the per-reader routes, nor the account-wide domain
// list, nor secret values. Deploy-state alone feeds the drift report,
// the domain-removal confirmation, the env sync and the post-follow
// tail.
func TestDeployState_KeyWithOnlyTheDeployAction(t *testing.T) {
	w := newStateWorld(t)
	w.refusePerReaders(http.StatusForbidden)
	w.status[routeSecretEnvVars] = http.StatusForbidden
	run := runWorldDeploy(t, w, goldenScenario{name: "deploy-key", flags: map[string]string{"force": "true", "follow": "true"}})

	if run.err != "<nil>" {
		t.Fatalf("deploy failed: %s\n%s", run.err, run)
	}
	for _, want := range []string{
		"WARNING: this deploy will REMOVE the following custom domain(s) attached to the app:\n  - old.example.com\n",
		"Note: this credential may not read secret values; secret values were not synced into .runos.k1.ab123.env.",
	} {
		if !strings.Contains(run.stderr, want) {
			t.Errorf("stderr lacks %q\n%s", want, run)
		}
	}
	for _, want := range []string{
		"─ yaml · drift",
		"─ env · drift",
		"─ code · 1 newer",
		"Recorded synthesized resourceRequirementClassId=\"app.sl1.beff\"",
		"App available at: https://demo.example.com",
	} {
		if !strings.Contains(run.stdout, want) {
			t.Errorf("stdout lacks %q\n%s", want, run)
		}
	}
	for _, bad := range []string{"drift check failed", "Warning: failed to fetch", "domain-removal gate skipped", "code drift check failed"} {
		if strings.Contains(run.stderr, bad) {
			t.Errorf("stderr carries %q: a gate fell back to a refused read\n%s", bad, run)
		}
	}
	// The env sync completed: the plain server key reached the local file
	// and the dependency id reached the yaml.
	if !strings.Contains(run.files, "FEATURE_X=\"on\"") || !strings.Contains(run.files, "id: pg1") {
		t.Errorf("env sync did not complete\n%s", run.files)
	}
	assertNoPerReaderRoute(t, w)
}

// TestDeployState_DomainGateSeesOnlyThisApp is criterion 3: another app's
// domain sits in the account list, and the gate cannot show it, because
// the gate reads deploy-state's `domains` and never the account list.
func TestDeployState_DomainGateSeesOnlyThisApp(t *testing.T) {
	w := newStateWorld(t)
	// Served if asked: the account list holds another app's domain.
	run := runWorldDeploy(t, w, goldenScenario{name: "domains", flags: map[string]string{"force": "true"}})
	if run.err != "<nil>" {
		t.Fatalf("deploy failed: %s", run.err)
	}
	if !strings.Contains(run.stderr, "  - old.example.com\n") {
		t.Errorf("the gate did not name this app's removed domain\n%s", run.stderr)
	}
	if strings.Contains(run.stdout+run.stderr, "other-app.example.org") {
		t.Errorf("another app's domain appeared in the output\n%s", run)
	}
	if n := w.count(routeDomains); n != 0 {
		t.Errorf("GET /acc1/domains was requested %d times; the gate must not read the account list", n)
	}
}

// TestDeployState_RequestCount is criterion 6: at most two deploy-state
// calls per deploy, one before the preparation and one after the follow
// (or after the upload without --follow), and no per-reader call.
func TestDeployState_RequestCount(t *testing.T) {
	for _, follow := range []bool{true, false} {
		name := "without follow"
		flags := map[string]string{"force": "true"}
		last := routeUpload
		if follow {
			name = "with follow"
			flags["follow"] = "true"
			last = routeJobs
		}
		t.Run(name, func(t *testing.T) {
			w := newStateWorld(t)
			run := runWorldDeploy(t, w, goldenScenario{name: name, flags: flags})
			if run.err != "<nil>" {
				t.Fatalf("deploy failed: %s", run.err)
			}
			order := w.order()
			var statePos []int
			prepare, lastPos := -1, -1
			for i, k := range order {
				switch k {
				case routeDeployState:
					statePos = append(statePos, i)
				case routePrepare:
					prepare = i
				case last:
					lastPos = i
				}
			}
			if len(statePos) != 2 {
				t.Fatalf("deploy-state requests = %d, want 2\n%v", len(statePos), order)
			}
			if statePos[0] > prepare {
				t.Errorf("first deploy-state request at %d, after the preparation at %d\n%v", statePos[0], prepare, order)
			}
			if statePos[1] < lastPos {
				t.Errorf("second deploy-state request at %d, before the last %s at %d\n%v", statePos[1], last, lastPos, order)
			}
			if n := w.count(routeSecretEnvVars); n > 2 {
				t.Errorf("secret value reads = %d, want at most one per phase", n)
			}
			assertNoPerReaderRoute(t, w)
		})
	}
}

// TestDeployState_SecretNamesFromTheLoadedState is test 7 (contract G):
// the names-only drift report, sync and guard of story 489 take
// secretEnvKeys from the one pre-deploy deploy-state answer.
func TestDeployState_SecretNamesFromTheLoadedState(t *testing.T) {
	w := newStateWorld(t)
	w.status[routeSecretEnvVars] = http.StatusForbidden
	run := runWorldDeploy(t, w, goldenScenario{name: "names", flags: map[string]string{"force": "true"}})
	if run.err != "<nil>" {
		t.Fatalf("deploy failed: %s", run.err)
	}
	order := w.order()
	before := 0
	for _, k := range order {
		if k == routePrepare {
			break
		}
		if k == routeDeployState {
			before++
		}
	}
	if before != 1 {
		t.Errorf("deploy-state requests before the preparation = %d, want 1\n%v", before, order)
	}
	assertNoPerReaderRoute(t, w)
}

// TestDeployState_RefusalsAndFallback is criterion 5. A 404 falls back to
// the per-reader routes with one stderr line. Any other answer is final:
// no per-reader route is called, and each gate keeps its present outcome
// for a failed read.
func TestDeployState_RefusalsAndFallback(t *testing.T) {
	t.Run("404 falls back with one line", func(t *testing.T) {
		for _, sc := range goldenScenarios {
			t.Run(sc.name, func(t *testing.T) {
				w := newStateWorld(t)
				w.stateStatus = http.StatusNotFound
				run := runWorldDeploy(t, w, sc)
				_, notes := withoutFallbackNote(run.stderr)
				if notes != 1 {
					t.Errorf("fallback lines on stderr = %d, want 1\n%s", notes, run.stderr)
				}
				if n := w.count(routeDeployState); n != 1 {
					t.Errorf("deploy-state requests = %d, want 1: a 404 holds for the whole deploy", n)
				}
				if w.count(routeApp) == 0 {
					t.Errorf("the per-reader routes were not used after the 404")
				}
			})
		}
	})

	t.Run("404 and the value read refused: the guard still refuses", func(t *testing.T) {
		w := newStateWorld(t)
		w.stateStatus = http.StatusNotFound
		w.status[routeSecretEnvVars] = http.StatusForbidden
		run := runWorldDeploy(t, w, goldenScenario{name: "guard", flags: map[string]string{"force": "true"}})
		if !strings.Contains(run.err, "does not give secret key names") {
			t.Errorf("error = %s, want the names-unavailable refusal", run.err)
		}
		if n := w.count(routePrepare); n != 0 {
			t.Errorf("preparation requests = %d, want 0", n)
		}
		if n := w.count(routeSecretEnvKeys); n != 0 {
			t.Errorf("secret-env-keys requests = %d, want 0", n)
		}
	})

	for _, tc := range []struct {
		name   string
		status int
	}{
		{"401", http.StatusUnauthorized},
		{"403", http.StatusForbidden},
		{"500", http.StatusInternalServerError},
		{"closed connection", -1},
	} {
		t.Run(tc.name+" with --force: each gate warns, no fallback", func(t *testing.T) {
			w := newStateWorld(t)
			w.stateStatus = tc.status
			run := runWorldDeploy(t, w, goldenScenario{name: tc.name, flags: map[string]string{"force": "true", "follow": "true"}})
			if run.err != "<nil>" {
				t.Fatalf("deploy failed: %s\n%s", run.err, run)
			}
			for _, want := range []string{
				"Warning: pre-deploy drift check failed",
				"Warning: pre-deploy code drift check failed",
				"Warning: domain-removal gate skipped",
				"Warning: failed to fetch dependencies",
				"Warning: failed to fetch env vars",
			} {
				if !strings.Contains(run.stderr, want) {
					t.Errorf("stderr lacks %q\n%s", want, run.stderr)
				}
			}
			if tc.status == http.StatusForbidden && !strings.Contains(run.stderr, "the deploy-state read needs the apps.deploy permission on this app") {
				t.Errorf("a 403 warning does not name the deploy permission\n%s", run.stderr)
			}
			if strings.Contains(run.stderr, deployStateFallbackNote) {
				t.Errorf("a %s printed the 404 fallback line", tc.name)
			}
			if strings.Contains(run.stdout, "App available at") {
				t.Errorf("the network-access line printed without a deploy-state answer")
			}
			assertNoPerReaderRoute(t, w)
		})
		t.Run(tc.name+" without --force: the code-drift gate refuses", func(t *testing.T) {
			w := newStateWorld(t)
			w.stateStatus = tc.status
			run := runWorldDeploy(t, w, goldenScenario{name: tc.name, flags: map[string]string{}})
			if !strings.Contains(run.err, "pre-deploy code drift check failed") {
				t.Errorf("error = %s, want the code-drift refusal", run.err)
			}
			if n := w.count(routePrepare); n != 0 {
				t.Errorf("preparation requests = %d, want 0", n)
			}
			assertNoPerReaderRoute(t, w)
		})
	}
}

// TestDeployState_VCSAppPath covers rows 1 and 18 of the request table:
// `runos deploy --app` checks the app from deploy-state, and the VCS
// follow tail prints the public link from the post-follow deploy-state.
func TestDeployState_VCSAppPath(t *testing.T) {
	w := newStateWorld(t)
	w.app["deployType"] = "vcs"
	w.refusePerReaders(http.StatusForbidden)
	srv := w.serve()
	setupScopedDeployEnv(t, srv.URL)
	c := newDeployTestCmd()
	for k, v := range map[string]string{
		"app": worldAppID, "cid": "k1", "sha": strings.Repeat("a", 40), "follow": "true", "yes": "true",
	} {
		if err := c.Flags().Set(k, v); err != nil {
			t.Fatalf("set --%s: %v", k, err)
		}
	}
	var runErr error
	var stdout string
	captureStderr(t, func() {
		stdout = captureStdout(t, func() { runErr = runDeploy(c, nil) })
	})
	if runErr != nil {
		t.Fatalf("deploy failed: %v", runErr)
	}
	if !strings.Contains(stdout, "App available at: https://demo.example.com") {
		t.Errorf("stdout lacks the public link\n%s", stdout)
	}
	if n := w.count(routeDeployState); n != 2 {
		t.Errorf("deploy-state requests = %d, want 2", n)
	}
	assertNoPerReaderRoute(t, w)
}
