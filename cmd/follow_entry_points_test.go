package cmd

import (
	"strings"
	"testing"
)

// followJobID is the job the follow commands follow; it has the UUID
// shape runos follow requires.
const followJobID = "55555555-5555-4555-8555-555555555555"

// followEntryPoint runs one of the four native follow entry points
// against w and returns the job id it followed and what it printed.
type followEntryPoint struct {
	name string
	run  func(t *testing.T, w *stateWorld, mode string) (jobID string, run matrixRun)
}

// runFollowCommand runs the real followCmd or jobsFollowCmd handler.
func runFollowCommand(t *testing.T, w *stateWorld, mode string, jobs bool) matrixRun {
	t.Helper()
	srv := w.serve()
	setupDeployTestEnv(t, srv.URL)
	flags := map[string]string{}
	applyRetiredFlagMode(t, flags, mode)
	c := followCmd
	if jobs {
		c = jobsFollowCmd
	}
	if flags["scoped"] != "" {
		if err := c.Flags().Set("scoped", "true"); err != nil {
			t.Fatalf("set --scoped: %v", err)
		}
		t.Cleanup(func() {
			_ = c.Flags().Set("scoped", "false")
			c.Flags().Lookup("scoped").Changed = false
		})
	}
	var runErr error
	var stdout string
	stderr := captureStderr(t, func() {
		stdout = captureStdout(t, func() { runErr = c.RunE(c, []string{followJobID}) })
	})
	errText := "<nil>"
	if runErr != nil {
		errText = runErr.Error()
	}
	out := "== error ==\n" + errText + "\n== stdout ==\n" + stdout + "== stderr ==\n" + stderr
	return matrixRun{requests: w.requests(), out: strings.ReplaceAll(out, srv.URL, "<URL>")}
}

var followEntryPoints = []followEntryPoint{
	{"deploy --follow", func(t *testing.T, w *stateWorld, mode string) (string, matrixRun) {
		flags := map[string]string{"cid": "k1", "yes": "true", "force": "true", "follow": "true"}
		applyRetiredFlagMode(t, flags, mode)
		return "job-1", runMatrixDeploy(t, w, "app: demo\nid: "+worldAppID+"\ndeployType: cli\nport: 3000\n", flags)
	}},
	{"VCS deploy --follow", func(t *testing.T, w *stateWorld, mode string) (string, matrixRun) {
		w.app["deployType"] = "vcs"
		flags := map[string]string{"cid": "k1", "yes": "true", "app": worldAppID, "sha": commitSHA, "follow": "true"}
		applyRetiredFlagMode(t, flags, mode)
		return "job-1", runMatrixDeploy(t, w, "", flags)
	}},
	{"runos follow", func(t *testing.T, w *stateWorld, mode string) (string, matrixRun) {
		return followJobID, runFollowCommand(t, w, mode, false)
	}},
	{"runos jobs follow", func(t *testing.T, w *stateWorld, mode string) (string, matrixRun) {
		return followJobID, runFollowCommand(t, w, mode, true)
	}},
}

// TestFollowEntryPoints_FirstReadRule is story 491 test 4 (criterion 5,
// ruling S1 as amended on question 453), for all four entry points: a
// 404 or a 403 on the first progress read falls back once to the
// general follow, whose answer is final; a 401 or a 5xx on the first
// read, and any refusal after a successful first read, are final.
func TestFollowEntryPoints_FirstReadRule(t *testing.T) {
	rows := []struct {
		name         string
		progress     []int
		jobStatus    int
		wantErr      bool
		wantProgress int
		wantGeneral  int
	}{
		{name: "first read 404: general follow", progress: []int{404}, wantProgress: 1, wantGeneral: 1},
		{name: "first read 403: general follow", progress: []int{403}, wantProgress: 1, wantGeneral: 1},
		{name: "first read 404, general refuses 403: final", progress: []int{404}, jobStatus: 403, wantErr: true, wantProgress: 1, wantGeneral: 1},
		{name: "first read 403, general refuses 404: final", progress: []int{403}, jobStatus: 404, wantErr: true, wantProgress: 1, wantGeneral: 1},
		{name: "first read 401: final", progress: []int{401}, wantErr: true, wantProgress: 1},
		{name: "first read 503: final", progress: []int{503}, wantErr: true, wantProgress: 1},
		{name: "200 then 404: final", progress: []int{200, 404}, wantErr: true, wantProgress: 2},
		{name: "200 then 403: final", progress: []int{200, 403}, wantErr: true, wantProgress: 2},
		{name: "progress serves the follow", progress: []int{200}, wantProgress: 1},
	}
	for _, ep := range followEntryPoints {
		for _, row := range rows {
			t.Run(ep.name+"/"+row.name, func(t *testing.T) {
				w := newStateWorld(t)
				w.progress = row.progress
				w.jobStatus = row.jobStatus
				jobID, run := ep.run(t, w, "plain")
				if row.wantErr != !strings.Contains(run.out, "== error ==\n<nil>\n") {
					t.Fatalf("wantErr %v, got:\n%s", row.wantErr, run.out)
				}
				progress, general := 0, 0
				for _, r := range run.requests {
					switch r {
					case "GET /jobs/" + jobID + "/deployment-progress":
						progress++
					case "GET /jobs/" + jobID:
						general++
					}
				}
				if progress != row.wantProgress || general != row.wantGeneral {
					t.Errorf("progress reads %d (want %d), general reads %d (want %d): %v",
						progress, row.wantProgress, general, row.wantGeneral, run.requests)
				}
				assertNoRetiredModeText(t, "follow output", run.out)
			})
		}
	}
}

// TestFollowEntryPoints_RetiredFlagChangesNothing: on every entry point
// the retired flag and variable give the same requests and output.
func TestFollowEntryPoints_RetiredFlagChangesNothing(t *testing.T) {
	for _, ep := range followEntryPoints {
		for _, progress := range [][]int{{404}, {401}} {
			var plain matrixRun
			for _, mode := range retiredFlagModes {
				t.Run(ep.name+"/"+mode, func(t *testing.T) {
					w := newStateWorld(t)
					w.progress = progress
					_, run := ep.run(t, w, mode)
					if mode == "plain" {
						plain = run
						return
					}
					if strings.Join(run.requests, "\n") != strings.Join(plain.requests, "\n") || run.out != plain.out {
						t.Errorf("%s run differs from a plain run\n--- %s ---\n%v\n%s\n--- plain ---\n%v\n%s",
							mode, mode, run.requests, run.out, plain.requests, plain.out)
					}
				})
			}
		}
	}
}
