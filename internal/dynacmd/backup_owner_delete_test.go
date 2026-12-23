package dynacmd

import (
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/backupfixture"
	"github.com/runos-official/cli/internal/manifest"
)

// The second step of an owner delete with --delete-backups (header ruling U1).

const (
	clusterPath = "/" + backupfixture.AccountID + "/clusters/" + backupfixture.ClusterID
	servicePath = "/" + backupfixture.AccountID + "/" + backupfixture.ClusterID + "/services/postgresql/" + backupfixture.ServiceID
)

var (
	clusterDelete = []string{"clusters", "delete", "abc123", "--delete-backups", "--yes"}
	serviceDelete = []string{"services", "postgresql", "delete", "ab123", "--delete-backups", "--yes"}
)

// twoDeletions queues two delete answers: the cluster set is deleted whole, and the service
// set is complete only when secondComplete says so.
func twoDeletions(t *testing.T, c *backupfixture.Conductor, secondComplete bool) {
	t.Helper()
	c.Accept("del-1", backupfixture.DeleteJobID)
	c.Accept("del-2", backupfixture.SecondJobID)
	c.DeletionJob(t, backupfixture.DeleteJobID, "completed", backupfixture.Finished("del-1", backupfixture.Deleted(backupfixture.KeyOne)))
	second := backupfixture.Refused(backupfixture.KeyThree)
	if secondComplete {
		second = backupfixture.Deleted(backupfixture.KeyThree)
	}
	c.DeletionJob(t, backupfixture.SecondJobID, "completed", backupfixture.Finished("del-2", second))
}

func clusterAnswer(t *testing.T, c *backupfixture.Conductor, notManaged []string, owners ...backupfixture.Owner) {
	t.Helper()
	c.On(http.MethodDelete, clusterPath, http.StatusOK, backupfixture.BackupOwnersResult(t, true, notManaged, owners...))
}

func wantDelete(kind, id, trigger string) map[string]string {
	return map[string]string{"ownerKind": kind, "ownerId": id, "trigger": trigger}
}

func assertDeletes(t *testing.T, c *backupfixture.Conductor, want ...map[string]string) {
	t.Helper()
	got := sentDeletes(t, c)
	if len(got) != len(want) {
		t.Fatalf("delete requests = %v, want %v", got, want)
	}
	for i := range want {
		if len(got[i]) != len(want[i]) {
			t.Errorf("delete %d body = %v, want %v", i, got[i], want[i])
		}
		for k, v := range want[i] {
			if got[i][k] != v {
				t.Errorf("delete %d %s = %q, want %q", i, k, got[i][k], v)
			}
		}
	}
}

func TestClusterDeleteWithoutTheOptionIsUnchanged(t *testing.T) {
	c := newBackupFixture(t)
	c.On(http.MethodDelete, clusterPath, http.StatusNoContent, "")
	run := runBackupCLI(t, c, "clusters", "delete", "abc123", "--yes")
	// stdout keeps its one empty line for scripts; stderr says what was deleted (FCR 3304).
	if run.err != nil || run.stdout != "\n" || run.stderr != "clusters delete succeeded: cid=abc123\n" {
		t.Errorf("err = %v, stdout = %q, stderr = %q", run.err, run.stdout, run.stderr)
	}
}

func TestClusterDeleteWithBackupsDeletesEachOwner(t *testing.T) {
	for _, secondComplete := range []bool{true, false} {
		c := newBackupFixture(t)
		clusterAnswer(t, c, []string{"media-store"}, backupfixture.ClusterOwner(), backupfixture.ServiceOwner())
		twoDeletions(t, c, secondComplete)

		run := runBackupCLI(t, c, clusterDelete...)

		assertDeletes(t, c, wantDelete("cluster", "abc123", "cluster_delete"), wantDelete("service", "postgresql-ab123", "cluster_delete"))
		if got := c.Requests(http.MethodDelete, "/clusters/"); len(got) != 1 || got[0].RawQuery != "deleteBackups=true" {
			t.Errorf("cluster delete requests = %v", got)
		}
		assertHolds(t, run.stdout, "media-store", backupfixture.KeyOne, backupfixture.KeyThree, "del-1", "del-2")
		if secondComplete {
			if run.err != nil {
				t.Errorf("two complete deletions: %v", run.err)
			}
			continue
		}
		assertHolds(t, run.stdout, backupfixture.DeniedReason)
		if run.err == nil {
			t.Fatal("an incomplete deletion must give a non-zero exit")
		}
		assertHolds(t, run.err.Error(), "the cluster is deleted", "1 of 2", "delete them by owner")
	}
}

func TestClusterDeleteWithBackupsGoesOnAfterARefusedDelete(t *testing.T) {
	c := newBackupFixture(t)
	clusterAnswer(t, c, nil, backupfixture.ClusterOwner(), backupfixture.ServiceOwner())
	c.RefuseDelete("deletion_in_progress", backupfixture.RunningReason)
	c.Accept("del-2", backupfixture.SecondJobID)
	c.DeletionJob(t, backupfixture.SecondJobID, "completed", backupfixture.Finished("del-2", backupfixture.Deleted(backupfixture.KeyThree)))

	run := runBackupCLI(t, c, clusterDelete...)

	if run.err == nil {
		t.Fatal("a refused delete request must give a non-zero exit")
	}
	assertHolds(t, run.stdout, backupfixture.RunningReason, "deletion_in_progress", backupfixture.KeyThree,
		"runos integrations backup-files delete 'intg1' --owner-kind 'cluster' --owner-id 'abc123' --trigger 'cluster_delete' --follow")
	assertDeletes(t, c, wantDelete("cluster", "abc123", "cluster_delete"), wantDelete("service", "postgresql-ab123", "cluster_delete"))
}

func TestClusterDeleteWithBackupsAndNoBackupFile(t *testing.T) {
	c := newBackupFixture(t)
	clusterAnswer(t, c, []string{})
	run := runBackupCLI(t, c, clusterDelete...)
	if run.err != nil {
		t.Fatal(run.err)
	}
	assertHolds(t, run.stdout, "RunOS found no backup file.")
	assertDeletes(t, c)
}

func TestClusterDeleteWithBackupsAndJSON(t *testing.T) {
	c := newBackupFixture(t)
	clusterAnswer(t, c, []string{"media-store"}, backupfixture.ClusterOwner(), backupfixture.ServiceOwner())
	twoDeletions(t, c, false)
	run := runBackupCLI(t, c, append(slices.Clone(clusterDelete), "--json")...)
	if run.err == nil {
		t.Fatal("an incomplete deletion must give a non-zero exit")
	}
	if document := oneJSONDocument(t, run.stdout); document["clusterDeleted"] != true {
		t.Errorf("stdout must stay the response: %s", run.stdout)
	}
	assertHolds(t, run.stderr, "media-store", backupfixture.KeyOne, backupfixture.KeyThree, backupfixture.DeniedReason)
}

func TestClusterDeleteWithTheOptionInABodyFile(t *testing.T) {
	c := newBackupFixture(t)
	clusterAnswer(t, c, nil, backupfixture.ClusterOwner())
	twoDeletions(t, c, true)
	file := filepath.Join(t.TempDir(), "body.yaml")
	if err := os.WriteFile(file, []byte("deleteBackups: true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run := runBackupCLI(t, c, "clusters", "delete", "abc123", "-f", file, "--yes")
	if run.err != nil {
		t.Fatal(run.err)
	}
	assertDeletes(t, c, wantDelete("cluster", "abc123", "cluster_delete"))
}

// The manifest can declare the boolean as a field or in input.flags.
func TestClusterDeleteWithTheOptionDeclaredAsAFlag(t *testing.T) {
	m := backupfixture.Manifest()
	for i := range m.Commands {
		if m.Commands[i].Command == "clusters/delete" {
			m.Commands[i].Input.Fields = m.Commands[i].Input.Fields[:1]
			m.Commands[i].Input.Flags = []manifest.Flag{{Name: "deleteBackups"}}
		}
	}
	c := newBackupFixture(t)
	clusterAnswer(t, c, nil, backupfixture.ClusterOwner())
	twoDeletions(t, c, true)
	run := runBackupManifest(t, c, m, clusterDelete...)
	if run.err != nil {
		t.Fatal(run.err)
	}
	assertDeletes(t, c, wantDelete("cluster", "abc123", "cluster_delete"))
}

// No delete by owner is sent when the owner delete was refused or failed, or when the
// invocation did not ask for it.
func TestNoDeleteByOwnerWithoutASuccessfulConfirmedOwnerDelete(t *testing.T) {
	owners := func(deleted bool) string {
		return backupfixture.BackupOwnersResult(t, deleted, nil, backupfixture.ClusterOwner())
	}
	tests := []struct {
		name      string
		status    int
		body      string
		args      []string
		wantError bool
	}{
		{"the cluster delete is refused", http.StatusConflict, `{"error":"the cluster still has nodes"}`, clusterDelete, true},
		{"the cluster delete fails", http.StatusInternalServerError, owners(true), clusterDelete, true},
		{"the answer does not say that the cluster is deleted", http.StatusOK, owners(false), clusterDelete, true},
		{"the answer holds no owner list", http.StatusNoContent, "", clusterDelete, true},
		{"an owner list without the option", http.StatusOK, owners(true), []string{"clusters", "delete", "abc123", "--yes"}, false},
		{"the option set to false", http.StatusOK, owners(true), []string{"clusters", "delete", "abc123", "--delete-backups=false", "--yes"}, false},
		{"no confirmation", http.StatusOK, owners(true), []string{"clusters", "delete", "abc123", "--delete-backups"}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newBackupFixture(t)
			c.On(http.MethodDelete, clusterPath, tt.status, tt.body)
			run := runBackupCLI(t, c, tt.args...)
			if tt.wantError != (run.err != nil) {
				t.Errorf("error = %v", run.err)
			}
			assertDeletes(t, c)
		})
	}
}

// An entry that does not name its owner whole sends nothing.
func TestAnIncompleteOwnerEntryIsNotSent(t *testing.T) {
	c := newBackupFixture(t)
	clusterAnswer(t, c, nil, backupfixture.Owner{IntegrationID: "intg1", OwnerKind: "cluster"})
	run := runBackupCLI(t, c, clusterDelete...)
	if run.err == nil {
		t.Fatal("an entry that cannot be sent must give a non-zero exit")
	}
	assertDeletes(t, c)
}

func TestOwnerDeleteWithoutABackupDeleteCommand(t *testing.T) {
	c := newBackupFixture(t)
	clusterAnswer(t, c, nil, backupfixture.ClusterOwner())
	m := backupfixture.Manifest()
	m.Commands = slices.DeleteFunc(m.Commands, func(c manifest.Command) bool { return c.Command == "integrations/backup-files/delete" })
	run := runBackupManifest(t, c, m, clusterDelete...)
	if run.err == nil {
		t.Fatal("files that cannot be deleted must give a non-zero exit")
	}
	assertHolds(t, run.stdout, "cluster abc123", "runos manifest update")
	assertDeletes(t, c)
}

func serviceAnswer(t *testing.T, c *backupfixture.Conductor, status string, notManaged []string, owners ...backupfixture.Owner) {
	t.Helper()
	c.On(http.MethodDelete, servicePath, http.StatusOK, `{"jobId":"`+backupfixture.ServiceJobID+`"}`)
	c.Job(backupfixture.ServiceJobID, status, backupfixture.BackupOwnersResult(t, false, notManaged, owners...))
}

func TestFollowedServiceDeleteWithBackupsDeletesEachOwner(t *testing.T) {
	for _, complete := range []bool{true, false} {
		c := newBackupFixture(t)
		serviceAnswer(t, c, "completed", []string{"media-store"}, backupfixture.ServiceOwner())
		result := backupfixture.Refused(backupfixture.KeyThree)
		if complete {
			result = backupfixture.Deleted(backupfixture.KeyThree)
		}
		c.Accept("del-2", backupfixture.SecondJobID)
		c.DeletionJob(t, backupfixture.SecondJobID, "completed", backupfixture.Finished("del-2", result))

		run := runBackupCLI(t, c, append(slices.Clone(serviceDelete), "--follow")...)

		assertDeletes(t, c, wantDelete("service", "postgresql-ab123", "service_delete"))
		assertHolds(t, run.stdout, "media-store", backupfixture.KeyThree)
		if complete != (run.err == nil) {
			t.Fatalf("error = %v with complete %v", run.err, complete)
		}
		if !complete {
			assertHolds(t, run.err.Error(), "the service is deleted", "1 of 1")
		}
	}
}

func TestNoDeleteByOwnerAfterAServiceDeleteThatDidNotComplete(t *testing.T) {
	for _, status := range []string{"failed", "cancelled", "timed_out"} {
		c := newBackupFixture(t)
		serviceAnswer(t, c, status, nil, backupfixture.ServiceOwner())
		run := runBackupCLI(t, c, append(slices.Clone(serviceDelete), "--follow")...)
		if run.err == nil {
			t.Errorf("%s: the follow must fail", status)
		}
		assertDeletes(t, c)
	}

	c := newBackupFixture(t)
	c.On(http.MethodDelete, servicePath, http.StatusForbidden, `{"error":"Forbidden: admin role required"}`)
	if run := runBackupCLI(t, c, append(slices.Clone(serviceDelete), "--follow")...); run.err == nil {
		t.Error("a refused service delete must fail")
	}
	assertDeletes(t, c)
	if got := c.Requests(http.MethodGet, "/jobs/"); len(got) != 0 {
		t.Errorf("a refused delete has no job: %v", got)
	}
}

// The user asked for the backup files to go. A job that names no owner list is not a success.
func TestFollowedServiceDeleteWithBackupsAndNoOwnerListFails(t *testing.T) {
	c := newBackupFixture(t)
	c.On(http.MethodDelete, servicePath, http.StatusOK, `{"jobId":"`+backupfixture.ServiceJobID+`"}`)
	c.Job(backupfixture.ServiceJobID, "completed", "")
	run := runBackupCLI(t, c, append(slices.Clone(serviceDelete), "--follow")...)
	if run.err == nil || !strings.Contains(run.err.Error(), "backup owners") {
		t.Errorf("error = %v", run.err)
	}
	assertDeletes(t, c)
}

func TestServiceDeleteWithBackupsWithoutFollow(t *testing.T) {
	for _, jsonOutput := range []bool{false, true} {
		c := newBackupFixture(t)
		c.On(http.MethodDelete, servicePath, http.StatusOK, `{"jobId":"`+backupfixture.ServiceJobID+`"}`)
		args := slices.Clone(serviceDelete)
		if jsonOutput {
			args = append(args, "--json")
		}
		run := runBackupCLI(t, c, args...)
		if run.err != nil {
			t.Fatal(run.err)
		}
		assertHolds(t, run.all(), "has deleted no backup file",
			"Follow the job: runos follow '"+backupfixture.ServiceJobID+"'",
			"that follow prints the delete command for each backup owner")
		if jsonOutput {
			oneJSONDocument(t, run.stdout)
		}
		assertDeletes(t, c)
	}

	c := newBackupFixture(t)
	c.On(http.MethodDelete, servicePath, http.StatusOK, `{"jobId":"`+backupfixture.ServiceJobID+`"}`)
	run := runBackupCLI(t, c, "services", "postgresql", "delete", "ab123", "--yes")
	assertLacks(t, run.all(), "backup")
}
