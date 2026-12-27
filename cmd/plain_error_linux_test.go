package cmd

import (
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/backupfixture"
	"github.com/runos-official/cli/internal/testterminal"
)

// The text of a failed job is plain text on a terminal, wherever a command prints it. The exit
// code is the one of the command.
func TestTheTextOfAFailedJobIsPlainTextOnATerminal(t *testing.T) {
	const (
		jobID = "11111111-1111-4111-8111-111111111111"
		app   = "/" + backupfixture.AccountID + "/" + backupfixture.ClusterID + "/apps/app01"
		plain = `one\rtwo\x1b[2Kthree`
	)
	pinned := []string{"--app", "app01", "--cid", backupfixture.ClusterID, "--sha", strings.Repeat("a", 40)}
	for _, tc := range []struct {
		name, result string
		args         []string
		exit         int
		want         []string
	}{
		{"follow", "", []string{"follow", jobID}, 1, []string{"Error: job failed: " + plain}},
		{"run that did not start", "", append(append([]string{"run"}, pinned...), "--", "true"), 1,
			[]string{"Run failed. Its command did not start, or its exit code is not known: " + plain, "Error: run failed: " + plain}},
		{"run", `,"result":{"exitCode":3}`, append(append([]string{"run"}, pinned...), "--", "true"), 3,
			[]string{"Run failed (exit code 3): " + plain, "Error: run failed with exit code 3: " + plain}},
		{"build", "", append([]string{"apps", "build", "--follow"}, pinned...), 1,
			[]string{"Build failed: " + plain, "Error: build failed: " + plain}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newFollowFixture(t)
			c.On(http.MethodGet, app, http.StatusOK, `{"id":"app01","deployType":"vcs"}`)
			c.On(http.MethodPost, app+"/run", http.StatusOK, `{"jobId":"`+jobID+`"}`)
			c.On(http.MethodPost, app+"/build", http.StatusOK, `{"jobId":"`+jobID+`"}`)
			c.On(http.MethodGet, "/jobs/"+jobID, http.StatusOK,
				`{"id":"`+jobID+`","status":"failed","error":"one\rtwo\u001b[2Kthree"`+tc.result+`}`)
			c.On(http.MethodGet, "/jobs/"+jobID+"/workitems", http.StatusOK, `{"jobId":"`+jobID+`","workItems":[]}`)
			command := exec.Command(cursorGuardBinary(t), tc.args...)

			got := testterminal.Record(t, func(terminal *os.File) {
				command.Stdout, command.Stderr = terminal, terminal
				_ = command.Run()
			})
			if code := command.ProcessState.ExitCode(); code != tc.exit {
				t.Errorf("exit code %d, want %d", code, tc.exit)
			}
			for _, want := range tc.want {
				if !strings.Contains(got, want) {
					t.Errorf("no %q in %q", want, got)
				}
			}
			if strings.ContainsAny(got, "\r\x1b") {
				t.Errorf("control characters in %q", got)
			}
		})
	}
}
