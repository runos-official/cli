package cmd

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/backupfixture"
	"github.com/runos-official/cli/internal/manifest"
)

const (
	exitJobID = "11111111-1111-4111-8111-111111111111"
	exitApp   = "/" + backupfixture.AccountID + "/" + backupfixture.ClusterID + "/apps/app01"
)

// runForJob runs the built CLI against a server that starts one job for every command here and
// answers its reads with jobStatus and job.
func runForJob(t *testing.T, jobStatus int, job string, args ...string) (exit int, stdout, stderr string) {
	t.Helper()
	c := newFollowFixture(t)
	m := backupfixture.Manifest()
	m.Commands = append(m.Commands, manifest.Command{
		Command: "maintenance-scripts/node-check/run", Method: http.MethodPost, MCP: []string{"write"},
		Endpoint: "/:aid/:cid/maintenance-scripts/node-check/run",
		Output:   &manifest.Output{Type: "object", Fields: []manifest.OutputField{{Name: "jobId"}}},
	})
	cacheManifest(t, m)
	cluster := "/" + backupfixture.AccountID + "/" + backupfixture.ClusterID
	accepted := `{"jobId":"` + exitJobID + `","uploadUrl":"/upload","token":"upload-token"}`
	c.On(http.MethodGet, exitApp, http.StatusOK, `{"id":"app01","deployType":"vcs"}`)
	for _, path := range []string{exitApp + "/run", exitApp + "/build", exitApp + "/deploy",
		cluster + "/services/harbor/build-image", cluster + "/maintenance-scripts/node-check/run", "/upload"} {
		c.On(http.MethodPost, path, http.StatusOK, accepted)
	}
	c.On(http.MethodGet, "/jobs/"+exitJobID, jobStatus, job)
	c.On(http.MethodGet, "/jobs/"+exitJobID+"/workitems", http.StatusOK, `{"jobId":"`+exitJobID+`","workItems":[]}`)

	command := exec.Command(cursorGuardBinary(t), args...)
	command.Dir = t.TempDir()
	if err := os.WriteFile(filepath.Join(command.Dir, "Dockerfile"), []byte("FROM scratch\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	command.Stdout, command.Stderr = &out, &errOut
	_ = command.Run()
	if len(c.Requests(http.MethodGet, "/jobs/"+exitJobID)) == 0 {
		t.Fatalf("the command did not read its job\nstdout: %s\nstderr: %s", out.String(), errOut.String())
	}
	return command.ProcessState.ExitCode(), out.String(), errOut.String()
}

func endedJob(status, result string) string {
	reason := ""
	if status != "completed" {
		reason = "the job did not finish"
	}
	return `{"id":"` + exitJobID + `","status":"` + status + `","error":"` + reason + `"` + result + `}`
}

func pinnedApp(command ...string) []string {
	return append(command, "--app", "app01", "--cid", backupfixture.ClusterID, "--sha", strings.Repeat("a", 40))
}

// A run ends with the exit code of its command. A run that did not succeed never ends with 0.
func TestARunThatDidNotSucceedNeverExitsWithZero(t *testing.T) {
	const unknown = "Its command did not start, or its exit code is not known"
	for _, tc := range []struct {
		name, status, result string
		exit                 int
		want                 string
	}{
		{"failed, null result", "failed", `,"result":null`, 1, unknown},
		{"failed, empty result", "failed", `,"result":{}`, 1, unknown},
		{"failed, no result", "failed", "", 1, unknown},
		{"failed, result of another kind", "failed", `,"result":"none"`, 1, unknown},
		{"failed, null exit code", "failed", `,"result":{"exitCode":null}`, 1, unknown},
		{"failed, exit code 3", "failed", `,"result":{"exitCode":3}`, 3, "Run failed (exit code 3): "},
		{"failed, exit code 124", "failed", `,"result":{"exitCode":124}`, 124, "Run failed (exit code 124): "},
		{"failed, exit code 0", "failed", `,"result":{"exitCode":0}`, 1, "Its command ended with exit code 0"},
		{"failed, exit code 256", "failed", `,"result":{"exitCode":256}`, 1, "Run failed (exit code 256): "},
		{"cancelled, null result", "cancelled", `,"result":null`, 1, "job cancelled"},
		{"cancelled, exit code 0", "cancelled", `,"result":{"exitCode":0}`, 1, "job cancelled"},
		{"cancelled, exit code 3", "cancelled", `,"result":{"exitCode":3}`, 3, "job cancelled"},
		{"timed out, null result", "timed_out", `,"result":null`, 1, "job timed out"},
		{"completed, exit code 3", "completed", `,"result":{"exitCode":3}`, 3, "Run failed (exit code 3): "},
		{"completed, exit code 0", "completed", `,"result":{"exitCode":0}`, 0, "Run completed successfully."},
		{"completed, null result", "completed", `,"result":null`, 0, "Run completed successfully."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			exit, stdout, stderr := runForJob(t, http.StatusOK, endedJob(tc.status, tc.result), append(pinnedApp("run"), "--", "true")...)
			if exit != tc.exit {
				t.Errorf("exit code %d, want %d", exit, tc.exit)
			}
			if !strings.Contains(stdout+stderr, tc.want) {
				t.Errorf("no %q in\nstdout: %s\nstderr: %s", tc.want, stdout, stderr)
			}
		})
	}
}

// With --json, exitCode is null when the exit code of the command is not known.
func TestTheRunDocumentNamesOnlyAKnownExitCode(t *testing.T) {
	for _, tc := range []struct {
		name, status, result, want string
		exit                       int
	}{
		{"not known", "failed", `,"result":null`, "null", 1},
		{"known", "failed", `,"result":{"exitCode":3}`, "3", 3},
		{"success", "completed", `,"result":{"exitCode":0}`, "0", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			exit, stdout, stderr := runForJob(t, http.StatusOK, endedJob(tc.status, tc.result), append(pinnedApp("run", "--json"), "--", "true")...)
			if exit != tc.exit {
				t.Errorf("exit code %d, want %d", exit, tc.exit)
			}
			var document map[string]json.RawMessage
			if err := json.NewDecoder(strings.NewReader(stdout)).Decode(&document); err != nil {
				t.Fatalf("%v\nstdout: %s\nstderr: %s", err, stdout, stderr)
			}
			if got := string(document["exitCode"]); got != tc.want {
				t.Errorf("exitCode %s, want %s", got, tc.want)
			}
		})
	}
}

// Every command that waits for a job ends with 0 only when the job completed.
func TestACommandThatWaitsForAJobExitsWithZeroOnlyWhenItCompleted(t *testing.T) {
	commands := map[string][]string{
		"run":                     append(pinnedApp("run"), "--", "true"),
		"apps build":              pinnedApp("apps", "build", "--follow"),
		"deploy":                  pinnedApp("deploy", "--follow"),
		"harbor build-image":      {"services", "harbor", "build-image", "--cid", backupfixture.ClusterID, "--context", ".", "--repo", "tool", "--tag", "v1", "--follow"},
		"follow":                  {"follow", exitJobID},
		"jobs follow":             {"jobs", "follow", exitJobID},
		"maintenance-scripts run": {"maintenance-scripts", "node-check", "run", "--cid", backupfixture.ClusterID, "--follow", "--yes"},
	}
	for name, args := range commands {
		for _, tc := range []struct {
			name, job string
			status    int
			exit      int
		}{
			{"failed, null result", endedJob("failed", `,"result":null`), http.StatusOK, 1},
			{"failed, empty result", endedJob("failed", `,"result":{}`), http.StatusOK, 1},
			{"failed, exit code 0", endedJob("failed", `,"result":{"exitCode":0}`), http.StatusOK, 1},
			{"cancelled", endedJob("cancelled", `,"result":null`), http.StatusOK, 1},
			{"timed out", endedJob("timed_out", `,"result":null`), http.StatusOK, 1},
			{"end not seen", `{"error":"not available"}`, http.StatusInternalServerError, 1},
			{"completed", endedJob("completed", `,"result":null`), http.StatusOK, 0},
		} {
			t.Run(name+"/"+tc.name, func(t *testing.T) {
				if exit, stdout, stderr := runForJob(t, tc.status, tc.job, args...); exit != tc.exit {
					t.Errorf("exit code %d, want %d\nstdout: %s\nstderr: %s", exit, tc.exit, stdout, stderr)
				}
			})
		}
	}
}
