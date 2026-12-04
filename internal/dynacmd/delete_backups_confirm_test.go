package dynacmd

import (
	"net/http"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/backupfixture"
	"github.com/runos-official/cli/internal/manifest"
)

// fixtureCommand returns one command of the backup fixture manifest.
func fixtureCommand(t *testing.T, command string) manifest.Command {
	t.Helper()
	for _, c := range backupfixture.Manifest().Commands {
		if c.Command == command {
			return c
		}
	}
	t.Fatalf("the fixture manifest has no command %q", command)
	return manifest.Command{}
}

// Finding 518: a delete that answers a job deletes backup files only with --follow. Without
// it, the question and the refusal without a terminal must not promise the file delete.
func TestConfirmationOfAJobDeleteWithoutFollowPromisesNoFileDelete(t *testing.T) {
	cmdDef := fixtureCommand(t, "services/postgresql/{id}/delete")
	argv := []string{backupfixture.ServiceID, "--delete-backups"}

	calls, err := runLeaf(t, cmdDef, argv...)
	if err == nil {
		t.Fatal("a run with no terminal and no --yes must exit non-zero")
	}
	if len(calls) != 0 {
		t.Errorf("requests = %q, want none", calls)
	}

	call, describeErr := describeCall(t, cmdDef, argv...)
	if describeErr != nil {
		t.Fatal(describeErr)
	}
	texts := map[string]string{
		"refusal": err.Error(),
		"prompt":  confirmationPrompt("services postgresql delete", call),
	}
	for name, text := range texts {
		if strings.Contains(text, "RunOS also deletes the backup files") {
			t.Errorf("%s promises a file delete that this call does not do: %s", name, text)
		}
		for _, want := range []string{
			"This call deletes no backup file", "Add --follow", `"runos follow <job-id>"`,
			"prints the delete command of each backup owner", "needs an approval",
		} {
			if !strings.Contains(text, want) {
				t.Errorf("%s lacks %q: %s", name, want, text)
			}
		}
	}
}

// A delete that waits for an approval answers 202 with the job id inside approval. No job is
// followed and no delete by owner is sent, with and without --follow. A normal accepted job
// beside it does run the second step. The texts of the job class rest on this.
func TestApprovalHeldDeleteSendsNoDeleteByOwner(t *testing.T) {
	const held = `{"approval":{"jobId":"held-job","requestId":"apr_0123456789ab","url":"https://id.example.com/approve","expiresAt":"2026-01-01T00:00:00Z","quorum":2}}`
	path := "/" + backupfixture.AccountID + "/" + backupfixture.ClusterID + "/services/postgresql/" + backupfixture.ServiceID

	for _, tc := range []struct {
		name        string
		answer      string
		argv        []string
		wantDeletes int
	}{
		{name: "held, with --follow", answer: held, argv: []string{"--follow"}},
		{name: "held, without --follow", answer: held},
		{name: "accepted, with --follow", answer: `{"jobId":"` + backupfixture.ServiceJobID + `"}`, argv: []string{"--follow"}, wantDeletes: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newBackupFixture(t)
			c.On(http.MethodDelete, path, http.StatusAccepted, tc.answer)
			c.Job(backupfixture.ServiceJobID, "completed", backupfixture.BackupOwnersResult(t, false, nil, backupfixture.ServiceOwner()))
			c.Accept("del-1", backupfixture.SecondJobID)
			c.DeletionJob(t, backupfixture.SecondJobID, "completed", backupfixture.Finished("del-1", backupfixture.Deleted(backupfixture.KeyThree)))

			run := runBackupCLI(t, c, append([]string{"services", "postgresql", "delete", backupfixture.ServiceID, "--delete-backups", "--yes"}, tc.argv...)...)

			if run.err != nil {
				t.Fatalf("%v\n%s", run.err, run.all())
			}
			if got := c.DeleteRequests(); len(got) != tc.wantDeletes {
				t.Errorf("delete requests = %v, want %d\n%s", got, tc.wantDeletes, run.all())
			}
			if tc.answer == held {
				if got := c.Requests(http.MethodGet, "/jobs/"); len(got) != 0 {
					t.Errorf("job reads = %v, want none", got)
				}
				assertHolds(t, run.all(), "RunOS answered no job to follow. This command has deleted no backup file.")
			}
		})
	}
}
