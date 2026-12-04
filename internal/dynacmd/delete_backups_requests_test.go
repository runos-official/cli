package dynacmd

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/backupfixture"
)

// wireOf lists the requests of a run that can change something, as "METHOD path?query body".
func wireOf(c *backupfixture.Conductor) []string {
	var sent []string
	for _, method := range []string{http.MethodDelete, http.MethodPost} {
		for _, r := range c.Requests(method, "/") {
			sent = append(sent, strings.TrimSpace(r.Method+" "+r.Path+"?"+r.RawQuery+" "+r.Body))
		}
	}
	return sent
}

// Criterion 7: the texts changed, and the requests of every delete shape did not. The
// literals are what the client sent before the change.
func TestRequestsOfEveryDeleteShapeAreUnchanged(t *testing.T) {
	const (
		cluster = "/acct1/clusters/abc123"
		pg      = "/acct1/abc123/services/postgresql/ab123"
		mysql   = "/acct1/abc123/services/mysql/ab123"
		thing   = "/acct1/abc123/things/ab123"
		second  = `POST /acct1/integrations/intg1/backup-files/delete? {"ownerId":"postgresql-ab123","ownerKind":"service","trigger":"service_delete"}`
		byOwner = `POST /acct1/integrations/intg1/backup-files/delete? {"ownerId":"abc123","ownerKind":"cluster","trigger":"cluster_delete"}`
	)
	job := `{"jobId":"` + backupfixture.ServiceJobID + `"}`
	for _, tc := range []struct {
		argv   []string
		path   string
		answer string
		want   []string
	}{
		{argv: []string{"clusters", "delete", "abc123"}, path: cluster, want: []string{"DELETE " + cluster + "?deleteBackups=false"}},
		{argv: []string{"clusters", "delete", "abc123", "--delete-backups"}, path: cluster, answer: "cluster", want: []string{"DELETE " + cluster + "?deleteBackups=true", byOwner}},
		{argv: []string{"services", "postgresql", "delete", "ab123"}, path: pg, answer: job, want: []string{"DELETE " + pg + "?deleteBackups=false"}},
		{argv: []string{"services", "postgresql", "delete", "ab123", "--delete-backups"}, path: pg, answer: job, want: []string{"DELETE " + pg + "?deleteBackups=true"}},
		{argv: []string{"services", "postgresql", "delete", "ab123", "--delete-backups", "--follow"}, path: pg, answer: job, want: []string{"DELETE " + pg + "?deleteBackups=true", second}},
		{argv: []string{"services", "mysql", "delete", "ab123", "--delete-backups"}, path: mysql, answer: job, want: []string{"DELETE " + mysql + "?deleteBackups=true"}},
		{argv: []string{"services", "mysql", "delete", "ab123", "--delete-backups", "--follow"}, path: mysql, answer: job, want: []string{"DELETE " + mysql + "?deleteBackups=true", second}},
		{argv: []string{"things", "delete", "ab123", "--follow"}, path: thing, answer: job, want: []string{"DELETE " + thing + "?"}},
	} {
		t.Run(strings.Join(tc.argv, " "), func(t *testing.T) {
			c := newBackupFixture(t)
			switch tc.answer {
			case "":
				c.On(http.MethodDelete, tc.path, http.StatusNoContent, "")
			case "cluster":
				c.On(http.MethodDelete, tc.path, http.StatusOK, backupfixture.BackupOwnersResult(t, true, nil, backupfixture.ClusterOwner()))
			default:
				c.On(http.MethodDelete, tc.path, http.StatusAccepted, tc.answer)
			}
			c.Job(backupfixture.ServiceJobID, "completed", backupfixture.BackupOwnersResult(t, false, nil, backupfixture.ServiceOwner()))
			c.Accept("del-1", backupfixture.DeleteJobID)
			c.DeletionJob(t, backupfixture.DeleteJobID, "completed", backupfixture.Finished("del-1", backupfixture.Deleted(backupfixture.KeyOne)))

			run := runBackupCLI(t, c, append(slices.Clone(tc.argv), "--yes")...)

			if run.err != nil {
				t.Fatalf("%v\n%s", run.err, run.all())
			}
			if got := wireOf(c); !slices.Equal(got, tc.want) {
				t.Errorf("requests = %q, want %q", got, tc.want)
			}
		})
	}
}
