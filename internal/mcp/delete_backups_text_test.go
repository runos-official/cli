package mcp

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/runos-official/cli/internal/backupfixture"
	"github.com/runos-official/cli/internal/dynacmd"
	"github.com/runos-official/cli/internal/manifest"
)

const (
	wantMCPDeletesBackups = "The text above describes the API request. With deleteBackups=true and confirm=true this tool sends the second step itself: it deletes the backup files of each backup owner, permanently. Do not send a backup delete again that the tool sent: the result names each one."

	wantMCPAfterJob = "The tool waits for the delete job, for at most 10 minutes. If the wait ends before the job ends, the tool deletes no backup file, and the result says how to delete them. If the delete needs an approval, this call deletes no backup file: send the delete by owner yourself after the service is gone."
)

func writeTools(m *manifest.Manifest) map[string]Tool {
	server := NewServer(m, NewCommandExecutor(m, "http://localhost:0"), "test", "write")
	tools := map[string]Tool{}
	for _, tool := range server.buildTools() {
		tools[tool.Name] = tool
	}
	return tools
}

// manifestTexts returns the fixture manifest with other texts of Conductor, so that the
// client text is checked after more than one wording of the manifest.
func manifestTexts(command, option string) *manifest.Manifest {
	m := backupfixture.Manifest()
	for i := range m.Commands {
		c := &m.Commands[i]
		if !dynacmd.DeclaresDeleteBackups(*c) {
			continue
		}
		c.Description = command
		for j := range c.Input.Fields {
			if c.Input.Fields[j].Name == "deleteBackups" {
				c.Input.Fields[j].Description = option
			}
		}
		for j := range c.Input.Flags {
			c.Input.Flags[j].Description = option
		}
	}
	return m
}

func optionText(cmdDef manifest.Command) string {
	for _, f := range cmdDef.Input.Fields {
		if f.Name == "deleteBackups" {
			return f.Description
		}
	}
	for _, f := range cmdDef.Input.Flags {
		if f.Name == "deleteBackups" {
			return f.Description
		}
	}
	return ""
}

// The wait that the text names is the wait that the server uses.
func TestMCPTextNamesTheWaitLimit(t *testing.T) {
	if want := fmt.Sprintf("for at most %d minutes", int(backupWaitLimit.Minutes())); !strings.Contains(mcpDeletesBackupsAfterJobText, want) {
		t.Errorf("text %q does not name the limit %v", mcpDeletesBackupsAfterJobText, backupWaitLimit)
	}
}

// A command with no manifest text still gets the text of this server and the notice.
func TestMCPTextOfACommandWithNoManifestText(t *testing.T) {
	tool := writeTools(manifestTexts("", ""))[mcpClusterTool]
	if want := wantMCPDeletesBackups + "\n\n" + withConfirmNotice(""); tool.Description != want {
		t.Errorf("description = %q, want %q", tool.Description, want)
	}
	if got := tool.InputSchema.Properties["deleteBackups"].Description; got != wantMCPDeletesBackups {
		t.Errorf("property = %q, want %q", got, wantMCPDeletesBackups)
	}
}

// Criterion 4: the tool description and the deleteBackups property of both classes say what
// the MCP server does, after the manifest text.
func TestMCPTextOfEveryDeleteThatDeclaresBackups(t *testing.T) {
	manifests := map[string]*manifest.Manifest{
		"the fixture texts": backupfixture.Manifest(),
		"texts that name the second step": manifestTexts(
			"Delete the owner. The request itself removes no backup file.",
			"A second step deletes the backup files permanently, and some clients send it by themselves"),
	}
	for name, m := range manifests {
		tools := writeTools(m)
		classes := map[bool]int{}
		for _, cmdDef := range m.Commands {
			if !dynacmd.DeclaresDeleteBackups(cmdDef) {
				continue
			}
			job := dynacmd.AnswersJob(cmdDef)
			classes[job]++
			want := wantMCPDeletesBackups
			if job {
				want += " " + wantMCPAfterJob
			}
			tool, ok := tools[manifestToolName(cmdDef.Command)]
			if !ok {
				t.Fatalf("%s: no tool for %s", name, cmdDef.Command)
			}
			property := tool.InputSchema.Properties["deleteBackups"]
			// The manifest text, then the text of this server, then the confirm notice.
			if got := cmdDef.Description + "\n\n" + want + "\n\n" + withConfirmNotice(""); tool.Description != got {
				t.Errorf("%s: description of %s = %q, want %q", name, tool.Name, tool.Description, got)
			}
			option := optionText(cmdDef)
			if !strings.HasPrefix(property.Description, strings.TrimSuffix(option, ".")) || !strings.HasSuffix(property.Description, ". "+want) {
				t.Errorf("%s: property of %s = %q, want the manifest text %q, then %q", name, tool.Name, property.Description, option, want)
			}
			if !job && strings.Contains(tool.Description+property.Description, "waits for the delete job") {
				t.Errorf("%s: %s speaks of a job", name, tool.Name)
			}
			if !slices.Contains(tool.InputSchema.Required, confirmArgName) {
				t.Errorf("%s: %s no longer requires confirm", name, tool.Name)
			}
		}
		if classes[true] < 2 || classes[false] < 1 {
			t.Fatalf("%s: classes = %v", name, classes)
		}
	}
}

// Criterion 7: a tool of a command without the option has the texts it had before.
func TestMCPTextOfADeleteWithoutTheOptionIsUnchanged(t *testing.T) {
	tool := writeTools(backupfixture.Manifest())["things_delete"]
	if want := withConfirmNotice(backupfixture.PlainDeleteDescription); tool.Description != want {
		t.Errorf("tool description = %q, want %q", tool.Description, want)
	}
	if got := tool.InputSchema.Properties["force"].Description; got != "Delete without a wait." {
		t.Errorf("property = %q, want it unchanged", got)
	}
	if _, ok := tool.InputSchema.Properties["deleteBackups"]; ok {
		t.Error("the tool gained a deleteBackups property")
	}
}

// A delete that waits for an approval answers no job id of its own. The tool sends no delete
// by owner, which is what its text says.
func TestMCPApprovalHeldDeleteSendsNoDeleteByOwner(t *testing.T) {
	const held = `{"approval":{"jobId":"held-job","requestId":"apr_0123456789ab","url":"https://id.example.com/approve","expiresAt":"2026-01-01T00:00:00Z","quorum":2}}`
	c, e := newMCPBackupFixture(t)
	c.On(http.MethodDelete, mcpServicePath, http.StatusAccepted, held)

	result, err := e.Execute(mcpServiceTool, map[string]any{"id": "ab123", "cid": "abc123", "deleteBackups": true, "confirm": true})

	if err != nil {
		t.Fatal(err)
	}
	assertToolHolds(t, result, "held-job")
	assertSentTriggers(t, c)
	if got := c.Requests(http.MethodGet, "/jobs/"); len(got) != 0 {
		t.Errorf("job reads = %v, want none", got)
	}
}

// The text of the job class: a wait that ends before the delete job ends sends no delete by
// owner, and the result says how to reach the delete commands.
func TestMCPServiceDeleteWhoseJobOutlivesTheWaitDeletesNoFile(t *testing.T) {
	previous := backupWaitLimit
	backupWaitLimit = 100 * time.Millisecond
	t.Cleanup(func() { backupWaitLimit = previous })

	c, e := newMCPBackupFixture(t)
	c.On(http.MethodDelete, mcpServicePath, http.StatusAccepted, `{"jobId":"`+backupfixture.ServiceJobID+`"}`)
	c.Job(backupfixture.ServiceJobID, "running", "")

	_, err := e.Execute(mcpServiceTool, map[string]any{"id": "ab123", "cid": "abc123", "deleteBackups": true, "confirm": true})

	if err == nil {
		t.Fatal("a wait that ends early is a tool error")
	}
	assertToolHolds(t, err.Error(), "This command has deleted no backup file",
		"tool jobs_follow with {\"job_id\":\""+backupfixture.ServiceJobID,
		"that follow prints the delete command for each backup owner")
	assertSentTriggers(t, c)
}

// Criterion 7: the requests of every delete tool are what the server sent before the change.
func TestMCPRequestsOfEveryDeleteShapeAreUnchanged(t *testing.T) {
	const (
		mysql   = "/acct1/abc123/services/mysql/ab123"
		thing   = "/acct1/abc123/things/ab123"
		second  = `POST /acct1/integrations/intg1/backup-files/delete? {"ownerId":"postgresql-ab123","ownerKind":"service","trigger":"service_delete"}`
		byOwner = `POST /acct1/integrations/intg1/backup-files/delete? {"ownerId":"abc123","ownerKind":"cluster","trigger":"cluster_delete"}`
	)
	service := map[string]any{"id": "ab123", "cid": "abc123"}
	for _, tc := range []struct {
		tool   string
		args   map[string]any
		backup bool
		path   string
		want   []string
	}{
		{tool: mcpClusterTool, args: map[string]any{"cid": "abc123"}, path: mcpClusterPath, want: []string{"DELETE " + mcpClusterPath + "?deleteBackups=false"}},
		{tool: mcpClusterTool, args: map[string]any{"cid": "abc123"}, backup: true, path: mcpClusterPath, want: []string{"DELETE " + mcpClusterPath + "?deleteBackups=true", byOwner}},
		{tool: mcpServiceTool, args: service, path: mcpServicePath, want: []string{"DELETE " + mcpServicePath + "?deleteBackups=false"}},
		{tool: mcpServiceTool, args: service, backup: true, path: mcpServicePath, want: []string{"DELETE " + mcpServicePath + "?deleteBackups=true", second}},
		{tool: "services_mysql_delete", args: service, backup: true, path: mysql, want: []string{"DELETE " + mysql + "?deleteBackups=true", second}},
		{tool: "things_delete", args: service, path: thing, want: []string{"DELETE " + thing + "?"}},
	} {
		c, e := newMCPBackupFixture(t)
		args := map[string]any{"confirm": true}
		for k, v := range tc.args {
			args[k] = v
		}
		if tc.backup {
			args["deleteBackups"] = true
		}
		switch {
		case tc.path == mcpClusterPath && tc.backup:
			c.On(http.MethodDelete, tc.path, http.StatusOK, backupfixture.BackupOwnersResult(t, true, nil, backupfixture.ClusterOwner()))
		case tc.path == mcpClusterPath:
			c.On(http.MethodDelete, tc.path, http.StatusNoContent, "")
		default:
			c.On(http.MethodDelete, tc.path, http.StatusAccepted, `{"jobId":"`+backupfixture.ServiceJobID+`"}`)
		}
		c.Job(backupfixture.ServiceJobID, "completed", backupfixture.BackupOwnersResult(t, false, nil, backupfixture.ServiceOwner()))
		c.Accept("del-1", backupfixture.DeleteJobID)
		c.DeletionJob(t, backupfixture.DeleteJobID, "completed", backupfixture.Finished("del-1", backupfixture.Deleted(backupfixture.KeyOne)))

		if _, err := e.Execute(tc.tool, args); err != nil {
			t.Fatalf("%s %v: %v", tc.tool, args, err)
		}
		var sent []string
		for _, method := range []string{http.MethodDelete, http.MethodPost} {
			for _, r := range c.Requests(method, "/") {
				sent = append(sent, strings.TrimSpace(r.Method+" "+r.Path+"?"+r.RawQuery+" "+r.Body))
			}
		}
		if !slices.Equal(sent, tc.want) {
			t.Errorf("%s %v requests = %q, want %q", tc.tool, args, sent, tc.want)
		}
	}
}
