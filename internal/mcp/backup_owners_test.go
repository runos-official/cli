package mcp

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/runos-official/cli/internal/backupfixture"
)

// The delete tools of backup files through the MCP executor (criteria 7 and 9).

const (
	mcpDeleteTool  = "integrations_backup-files_delete"
	mcpClusterTool = "clusters_delete"
	mcpServiceTool = "services_postgresql_delete"

	mcpClusterPath = "/" + backupfixture.AccountID + "/clusters/" + backupfixture.ClusterID
	mcpServicePath = "/" + backupfixture.AccountID + "/" + backupfixture.ClusterID + "/services/postgresql/" + backupfixture.ServiceID
)

func newMCPBackupFixture(t *testing.T) (*backupfixture.Conductor, *CommandExecutor) {
	t.Helper()
	c := backupfixture.New(t)
	c.SetupHome(t)
	return c, NewCommandExecutor(backupfixture.Manifest(), c.URL)
}

// toolText returns what the caller of a tool reads, from a success or from a tool error.
func toolText(result string, err error) string {
	if err != nil {
		return err.Error()
	}
	return result
}

func assertToolHolds(t *testing.T, text string, wanted ...string) {
	t.Helper()
	for _, w := range wanted {
		if !strings.Contains(text, w) {
			t.Errorf("tool result lacks %q:\n%s", w, text)
		}
	}
}

func assertSentTriggers(t *testing.T, c *backupfixture.Conductor, triggers ...string) {
	t.Helper()
	sent := c.DeleteRequests()
	if len(sent) != len(triggers) {
		t.Fatalf("delete requests = %v, want %d", sent, len(triggers))
	}
	for i, r := range sent {
		var body map[string]any
		if err := json.Unmarshal([]byte(r.Body), &body); err != nil {
			t.Fatal(err)
		}
		if got, _ := body["trigger"].(string); got != triggers[i] {
			t.Errorf("delete %d trigger = %q, want %q", i, got, triggers[i])
		}
	}
}

func ownerDeleteArgs() map[string]any {
	return map[string]any{"integrationId": "intg1", "ownerKind": "cluster", "ownerId": "abc123", "confirm": true}
}

func TestMCPBackupDeleteReportsTheDeletion(t *testing.T) {
	partly := backupfixture.Finished("del-1", backupfixture.Deleted(backupfixture.KeyOne), backupfixture.Refused(backupfixture.KeyTwo))
	partly.NextCursor = "p2"
	rest := partly
	rest.Results, rest.NextCursor = []backupfixture.Result{backupfixture.Refused(backupfixture.KeyThree)}, ""
	complete := backupfixture.Finished("del-1", backupfixture.Deleted(backupfixture.KeyOne))

	tests := []struct {
		name, status string
		deletion     backupfixture.Deletion
		wantError    bool
		keys         []string
	}{
		{"complete", "completed", complete, false, []string{backupfixture.KeyOne}},
		{"incomplete", "completed", partly, true, []string{backupfixture.KeyOne, backupfixture.KeyTwo, backupfixture.KeyThree}},
		{"timed out", "timed_out", partly, true, []string{backupfixture.KeyOne, backupfixture.KeyTwo, backupfixture.KeyThree}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, e := newMCPBackupFixture(t)
			c.Accept("del-1", backupfixture.DeleteJobID)
			c.DeletionJob(t, backupfixture.DeleteJobID, tt.status, tt.deletion)
			if tt.deletion.NextCursor != "" {
				c.DeletionPage(t, "p2", rest)
			}
			result, err := e.Execute(mcpDeleteTool, ownerDeleteArgs())
			if tt.wantError != (err != nil) {
				t.Fatalf("error = %v", err)
			}
			text := toolText(result, err)
			assertToolHolds(t, text, append(tt.keys, "del-1", backupfixture.DeleteJobID, "outcome:     deleted")...)
			if tt.wantError {
				assertToolHolds(t, text, "outcome:     refused", backupfixture.DeniedReason)
			}
		})
	}
}

func TestMCPDeletesWithoutConfirmSendNothing(t *testing.T) {
	calls := map[string]map[string]any{
		mcpDeleteTool:  {"integrationId": "intg1", "ownerKind": "cluster", "ownerId": "abc123"},
		mcpClusterTool: {"cid": "abc123", "deleteBackups": true},
		mcpServiceTool: {"id": "ab123", "cid": "abc123", "deleteBackups": true},
	}
	for tool, args := range calls {
		c, e := newMCPBackupFixture(t)
		if _, err := e.Execute(tool, args); err == nil {
			t.Errorf("%s ran without confirm", tool)
		}
		if sent := append(c.Requests(http.MethodDelete, "/"), c.Requests(http.MethodPost, "/")...); len(sent) != 0 {
			t.Errorf("%s sent %v", tool, sent)
		}
	}
}

func TestMCPClusterDeleteWithBackupsRunsTheSecondStep(t *testing.T) {
	for _, secondComplete := range []bool{true, false} {
		c, e := newMCPBackupFixture(t)
		c.On(http.MethodDelete, mcpClusterPath, http.StatusOK,
			backupfixture.BackupOwnersResult(t, true, []string{"media-store"}, backupfixture.ClusterOwner(), backupfixture.ServiceOwner()))
		second := backupfixture.Refused(backupfixture.KeyThree)
		if secondComplete {
			second = backupfixture.Deleted(backupfixture.KeyThree)
		}
		c.Accept("del-1", backupfixture.DeleteJobID)
		c.Accept("del-2", backupfixture.SecondJobID)
		c.DeletionJob(t, backupfixture.DeleteJobID, "completed", backupfixture.Finished("del-1", backupfixture.Deleted(backupfixture.KeyOne)))
		c.DeletionJob(t, backupfixture.SecondJobID, "completed", backupfixture.Finished("del-2", second))

		result, err := e.Execute(mcpClusterTool, map[string]any{"cid": "abc123", "deleteBackups": true, "confirm": true})

		if secondComplete != (err == nil) {
			t.Fatalf("error = %v with complete %v", err, secondComplete)
		}
		assertToolHolds(t, toolText(result, err), `"clusterDeleted": true`, "media-store",
			backupfixture.KeyOne, backupfixture.KeyThree, "del-1", "del-2")
		assertSentTriggers(t, c, "cluster_delete", "cluster_delete")
	}
}

func TestMCPClusterDeleteWithoutTheOptionIsUnchanged(t *testing.T) {
	c, e := newMCPBackupFixture(t)
	c.On(http.MethodDelete, mcpClusterPath, http.StatusNoContent, "")
	result, err := e.Execute(mcpClusterTool, map[string]any{"cid": "abc123", "confirm": true})
	if err != nil || result != "clusters/delete succeeded (204 No Content)" {
		t.Errorf("result = %q, err = %v", result, err)
	}
	assertSentTriggers(t, c)
}

func TestMCPServiceDeleteWithBackupsWaitsAndRunsTheSecondStep(t *testing.T) {
	for _, status := range []string{"completed", "failed"} {
		c, e := newMCPBackupFixture(t)
		c.On(http.MethodDelete, mcpServicePath, http.StatusOK, `{"jobId":"`+backupfixture.ServiceJobID+`"}`)
		c.Job(backupfixture.ServiceJobID, status, backupfixture.BackupOwnersResult(t, false, nil, backupfixture.ServiceOwner()))
		c.Accept("del-2", backupfixture.SecondJobID)
		c.DeletionJob(t, backupfixture.SecondJobID, "completed", backupfixture.Finished("del-2", backupfixture.Deleted(backupfixture.KeyThree)))

		result, err := e.Execute(mcpServiceTool, map[string]any{"id": "ab123", "cid": "abc123", "deleteBackups": true, "confirm": true})

		if status == "completed" {
			if err != nil {
				t.Fatal(err)
			}
			assertToolHolds(t, result, backupfixture.ServiceJobID, backupfixture.KeyThree)
			assertSentTriggers(t, c, "service_delete")
			continue
		}
		if err == nil {
			t.Fatal("a service delete that failed is a tool error")
		}
		assertSentTriggers(t, c)
	}
}

// A wait that ends early is an error. It names the deletion that was sent, with the tools that
// follow and read it, and the owners whose delete was not sent. No delete starts after the limit
// (FCR 3313).
func TestMCPDeleteWhoseWaitEndsEarlySendsNoFurtherDelete(t *testing.T) {
	previous := backupWaitLimit
	t.Cleanup(func() { backupWaitLimit = previous })
	for _, tc := range []struct {
		name     string
		limit    time.Duration
		triggers []string
		want     []string
	}{
		{"before the first delete", time.Nanosecond, nil, []string{"cluster abc123 in integration intg1", "service postgresql-ab123 in integration intg1", "the wait ended before 2 of 2 backup deletes were sent"}},
		{"during the follow of the first delete", 2 * time.Second, []string{"cluster_delete"}, []string{
			"service postgresql-ab123 in integration intg1", "the wait ended before 1 of 2 backup deletes were sent, and 1 sent delete did not complete",
			"tool jobs_follow with {\"job_id\":\"" + backupfixture.DeleteJobID,
			"tool integrations_backup-deletions_show with {\"deletionId\":\"del-1\",\"integrationId\":\"intg1\"}"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			backupWaitLimit = tc.limit
			c, e := newMCPBackupFixture(t)
			c.On(http.MethodDelete, mcpClusterPath, http.StatusOK,
				backupfixture.BackupOwnersResult(t, true, nil, backupfixture.ClusterOwner(), backupfixture.ServiceOwner()))
			c.Accept("del-1", backupfixture.DeleteJobID)
			c.Accept("del-2", backupfixture.SecondJobID)
			c.Job(backupfixture.DeleteJobID, "running", "null")
			c.Job(backupfixture.SecondJobID, "running", "null")

			_, err := e.Execute(mcpClusterTool, map[string]any{"cid": "abc123", "deleteBackups": true, "confirm": true})

			if err == nil {
				t.Fatal("a wait that ends early is an error")
			}
			assertToolHolds(t, err.Error(), tc.want...)
			assertSentTriggers(t, c, tc.triggers...)
		})
	}
}

func TestMCPRefusedClusterDeleteSendsNoDeleteByOwner(t *testing.T) {
	c, e := newMCPBackupFixture(t)
	c.On(http.MethodDelete, mcpClusterPath, http.StatusConflict, `{"error":"the cluster still has nodes"}`)
	if _, err := e.Execute(mcpClusterTool, map[string]any{"cid": "abc123", "deleteBackups": true, "confirm": true}); err == nil {
		t.Fatal("a refused cluster delete is a tool error")
	}
	assertSentTriggers(t, c)
}

// jobs_follow runs the real CLI as a subprocess. It carries the read-only hint and no
// confirmation, so it never sends a delete.
func TestMCPJobsFollowReportsAndNeverDeletes(t *testing.T) {
	useRunosBinary(t, buildRunosBinaryForTest(t))
	s := &Server{}

	t.Run("a completed service delete", func(t *testing.T) {
		c, _ := newMCPBackupFixture(t)
		c.Job(backupfixture.ServiceJobID, "completed", backupfixture.BackupOwnersResult(t, false, []string{"media-store"}, backupfixture.ServiceOwner()))
		result, err := s.handleJobsCommand("jobs_follow", map[string]any{"job_id": backupfixture.ServiceJobID})
		if err != nil {
			t.Fatal(err)
		}
		assertToolHolds(t, result, "media-store",
			"runos integrations backup-files delete 'intg1' --owner-kind 'service' --owner-id 'postgresql-ab123' --trigger 'service_delete' --follow")
		assertSentTriggers(t, c)
	})

	t.Run("an incomplete deletion", func(t *testing.T) {
		c, _ := newMCPBackupFixture(t)
		c.DeletionJob(t, backupfixture.DeleteJobID, "completed",
			backupfixture.Finished("del-1", backupfixture.Deleted(backupfixture.KeyOne), backupfixture.Refused(backupfixture.KeyTwo)))
		_, err := s.handleJobsCommand("jobs_follow", map[string]any{"job_id": backupfixture.DeleteJobID})
		if err == nil {
			t.Fatal("an incomplete deletion is a tool error")
		}
		assertToolHolds(t, err.Error(), backupfixture.KeyOne, backupfixture.KeyTwo, "outcome:     refused")
		assertSentTriggers(t, c)
	})
}

func TestMCPJobsFollowDescriptionNamesTheBackupRules(t *testing.T) {
	tool := staticJobsTools("read")[0]
	if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
		t.Fatal("jobs_follow stays read-only")
	}
	assertToolHolds(t, tool.Description, "backup files ends as an error when a file remains", "sends no delete")
}
