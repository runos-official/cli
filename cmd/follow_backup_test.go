package cmd

import (
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/backupfixture"
	"github.com/runos-official/cli/internal/dynacmd"
	"github.com/runos-official/cli/internal/manifest"
	"github.com/spf13/cobra"
)

// `runos follow` and `runos jobs follow` report a deletion of backup files, and print the
// second step of a service delete. They never send a delete (ruling on question 538).

type followRun struct {
	stdout, stderr string
	err            error
}

var nativeFollowCommands = map[string]*cobra.Command{"runos follow": followCmd, "runos jobs follow": jobsFollowCmd}

func runNativeFollow(t *testing.T, command *cobra.Command, jobID string, jsonOutput bool) followRun {
	t.Helper()
	if jsonOutput {
		if err := command.Flags().Set("json", "true"); err != nil {
			t.Fatal(err)
		}
		defer func() { _ = command.Flags().Set("json", "false") }()
	}
	var run followRun
	run.stderr = captureStderr(t, func() {
		run.stdout = captureStdout(t, func() { run.err = command.RunE(command, []string{jobID}) })
	})
	return run
}

func newFollowFixture(t *testing.T) *backupfixture.Conductor {
	t.Helper()
	c := backupfixture.New(t)
	c.SetupHome(t)
	return c
}

func cacheManifest(t *testing.T, m *manifest.Manifest) {
	t.Helper()
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(os.Getenv("HOME"), ".runos", "manifest.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func manifestWithout(command string) *manifest.Manifest {
	m := backupfixture.Manifest()
	m.Commands = slices.DeleteFunc(m.Commands, func(c manifest.Command) bool { return c.Command == command })
	return m
}

const printedServiceDelete = "runos integrations backup-files delete 'intg1' --owner-kind 'service' --owner-id 'postgresql-ab123' --trigger 'service_delete' --follow"

func TestFollowOfAServiceDeletePrintsTheSecondStepAndSendsNothing(t *testing.T) {
	for name, command := range nativeFollowCommands {
		t.Run(name, func(t *testing.T) {
			c := newFollowFixture(t)
			c.Job(backupfixture.ServiceJobID, "completed",
				backupfixture.BackupOwnersResult(t, false, []string{"media-store"}, backupfixture.ServiceOwner(), backupfixture.ClusterOwner()))

			run := runNativeFollow(t, command, backupfixture.ServiceJobID, false)

			if run.err != nil {
				t.Fatalf("the exit follows the job: %v", run.err)
			}
			for _, wanted := range []string{"delete: " + printedServiceDelete,
				"delete: runos integrations backup-files delete 'intg1' --owner-kind 'cluster' --owner-id 'abc123' --trigger 'service_delete' --follow",
				"media-store", "This command deletes no backup file."} {
				if !strings.Contains(run.stdout, wanted) {
					t.Errorf("output lacks %q:\n%s", wanted, run.stdout)
				}
			}
			if got := c.DeleteRequests(); len(got) != 0 {
				t.Errorf("a follow sent a delete: %v", got)
			}
		})
	}
}

// The printed command is one that the CLI builds from the same manifest and that sends the
// delete of that owner.
func TestThePrintedDeleteCommandRuns(t *testing.T) {
	c := newFollowFixture(t)
	c.Accept("del-1", backupfixture.DeleteJobID)
	c.DeletionJob(t, backupfixture.DeleteJobID, "completed", backupfixture.Finished("del-1", backupfixture.Deleted(backupfixture.KeyThree)))
	out, err := exec.Command("sh", "-c", `runos() { printf '%s\n' "$@"; }; `+printedServiceDelete).Output()
	if err != nil {
		t.Fatal(err)
	}
	root := &cobra.Command{Use: "runos"}
	root.AddCommand(dynacmd.NewBuilder(backupfixture.Manifest(), dynacmd.NewExecutor(c.URL)).BuildCommands()...)
	root.SetArgs(append(strings.Split(strings.TrimSuffix(string(out), "\n"), "\n"), "--yes"))
	captureStdout(t, func() { err = root.Execute() })
	if err != nil {
		t.Fatal(err)
	}
	sent := c.DeleteRequests()
	if len(sent) != 1 || sent[0].Body != `{"ownerId":"postgresql-ab123","ownerKind":"service","trigger":"service_delete"}` {
		t.Errorf("delete requests = %v", sent)
	}
}

func TestFollowOfAServiceDeleteThatNamesNoBackupFile(t *testing.T) {
	c := newFollowFixture(t)
	c.Job(backupfixture.ServiceJobID, "completed", backupfixture.BackupOwnersResult(t, false, nil))
	run := runNativeFollow(t, followCmd, backupfixture.ServiceJobID, false)
	if run.err != nil || !strings.Contains(run.stdout, "RunOS found no backup file.") {
		t.Errorf("err = %v:\n%s", run.err, run.stdout)
	}
}

func TestFollowOfAnUnfinishedOrOrdinaryServiceDelete(t *testing.T) {
	tests := []struct{ name, status, result, wantError string }{
		{"failed with owners", "failed", `{"backupOwners":[{"integrationId":"intg1","ownerKind":"service","ownerId":"postgresql-ab123","kind":"postgresql"}]}`, "job failed: the job did not finish"},
		{"timed out", "timed_out", "", "job timed out: the job did not finish"},
		{"completed without the fields", "completed", `{"other":true}`, ""},
		{"completed without a result", "completed", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newFollowFixture(t)
			c.Job(backupfixture.ServiceJobID, tt.status, tt.result)
			run := runNativeFollow(t, followCmd, backupfixture.ServiceJobID, false)
			got := ""
			if run.err != nil {
				got = run.err.Error()
			}
			if got != tt.wantError {
				t.Errorf("error = %q, want %q", got, tt.wantError)
			}
			if strings.Contains(strings.ToLower(run.stdout+run.stderr), "backup") {
				t.Errorf("no backup text belongs here:\n%s", run.stdout+run.stderr)
			}
			if sent := c.DeleteRequests(); len(sent) != 0 {
				t.Errorf("a follow sent a delete: %v", sent)
			}
		})
	}
}

func TestFollowOfADeletionJob(t *testing.T) {
	complete := backupfixture.Finished("del-1", backupfixture.Deleted(backupfixture.KeyOne))
	partly := backupfixture.Finished("del-1", backupfixture.Deleted(backupfixture.KeyOne), backupfixture.Refused(backupfixture.KeyTwo))
	partly.ReasonCode, partly.Reason = "interrupted", backupfixture.InterruptedReason
	tests := []struct {
		name, status string
		deletion     backupfixture.Deletion
		wantFailure  bool
	}{
		{"completed and complete", "completed", complete, false},
		{"completed and incomplete", "completed", partly, true},
		{"failed", "failed", partly, true},
		{"timed out", "timed_out", partly, true},
	}
	for name, command := range nativeFollowCommands {
		for _, tt := range tests {
			t.Run(name+"/"+tt.name, func(t *testing.T) {
				c := newFollowFixture(t)
				c.DeletionJob(t, backupfixture.DeleteJobID, tt.status, tt.deletion)
				run := runNativeFollow(t, command, backupfixture.DeleteJobID, false)
				if tt.wantFailure != (run.err != nil) {
					t.Fatalf("error = %v", run.err)
				}
				for _, r := range tt.deletion.Results {
					if !strings.Contains(run.stdout, r.Key) || !strings.Contains(run.stdout, r.Reason) {
						t.Errorf("output lacks %s:\n%s", r.Key, run.stdout)
					}
				}
				if got := len(c.Requests(http.MethodGet, "/backup-deletions/del-1")); got != 1 {
					t.Errorf("deletion reads = %d", got)
				}
			})
		}
	}
}

func TestFollowOfADeletionJobWithJSON(t *testing.T) {
	c := newFollowFixture(t)
	c.DeletionJob(t, backupfixture.DeleteJobID, "completed", backupfixture.Finished("del-1", backupfixture.Refused(backupfixture.KeyTwo)))
	run := runNativeFollow(t, followCmd, backupfixture.DeleteJobID, true)
	if run.err == nil {
		t.Fatal("an incomplete delete must fail")
	}
	var document map[string]any
	if err := json.Unmarshal([]byte(run.stdout), &document); err != nil || document["id"] != backupfixture.DeleteJobID {
		t.Errorf("stdout must stay the job status: %v\n%s", err, run.stdout)
	}
	if !strings.Contains(run.stderr, backupfixture.KeyTwo) {
		t.Errorf("the report belongs on stderr:\n%s", run.stderr)
	}
}

// A cached command list that is older than the feature cannot name the commands. The output
// says so, and the exit code stays right.
func TestFollowWithACommandListThatLacksTheBackupCommands(t *testing.T) {
	t.Run("a service delete", func(t *testing.T) {
		c := newFollowFixture(t)
		cacheManifest(t, manifestWithout("integrations/backup-files/delete"))
		c.Job(backupfixture.ServiceJobID, "completed", backupfixture.BackupOwnersResult(t, false, nil, backupfixture.ServiceOwner()))
		run := runNativeFollow(t, followCmd, backupfixture.ServiceJobID, false)
		for _, wanted := range []string{"integration intg1: service postgresql-ab123 (postgresql)",
			"has no backup delete command", "runos manifest update", "runos follow '" + backupfixture.ServiceJobID + "'"} {
			if !strings.Contains(run.stdout, wanted) {
				t.Errorf("output lacks %q:\n%s", wanted, run.stdout)
			}
		}
		if run.err != nil {
			t.Errorf("the exit follows the job: %v", run.err)
		}
	})
	t.Run("no cached list at all", func(t *testing.T) {
		c := newFollowFixture(t)
		if err := os.Remove(filepath.Join(os.Getenv("HOME"), ".runos", "manifest.json")); err != nil {
			t.Fatal(err)
		}
		c.DeletionJob(t, backupfixture.DeleteJobID, "completed", backupfixture.Finished("del-1", backupfixture.Refused(backupfixture.KeyOne)))
		run := runNativeFollow(t, followCmd, backupfixture.DeleteJobID, false)
		if run.err == nil || !strings.Contains(run.stdout, "The files are not shown") {
			t.Errorf("err = %v:\n%s", run.err, run.stdout)
		}
	})
	for _, complete := range []bool{true, false} {
		c := newFollowFixture(t)
		cacheManifest(t, manifestWithout("integrations/backup-deletions/show"))
		result := backupfixture.Deleted(backupfixture.KeyOne)
		if !complete {
			result = backupfixture.Refused(backupfixture.KeyOne)
		}
		c.DeletionJob(t, backupfixture.DeleteJobID, "completed", backupfixture.Finished("del-1", result))
		run := runNativeFollow(t, followCmd, backupfixture.DeleteJobID, false)
		if complete != (run.err == nil) {
			t.Errorf("error = %v with complete %v", run.err, complete)
		}
		if !strings.Contains(run.stdout, "The files are not shown") || strings.Contains(run.stdout, backupfixture.KeyOne) {
			t.Errorf("unexpected output:\n%s", run.stdout)
		}
	}
}
