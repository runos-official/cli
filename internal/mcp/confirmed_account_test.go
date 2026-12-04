package mcp

import (
	"io"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/backupfixture"
	"github.com/runos-official/cli/internal/config"
)

// The tests of one confirmation and one sign-in through the MCP executor. The table is the
// table of the command line.

func TestMCPOneConfirmationCoversOneSignIn(t *testing.T) {
	calls := map[backupfixture.DeleteKind]struct {
		tool string
		args func() map[string]any
	}{
		backupfixture.ClusterDeleteKind: {mcpClusterTool, func() map[string]any {
			return map[string]any{"cid": "abc123", "deleteBackups": true, "confirm": true}
		}},
		backupfixture.ServiceDeleteKind: {mcpServiceTool, func() map[string]any {
			return map[string]any{"id": "ab123", "cid": "abc123", "deleteBackups": true, "confirm": true}
		}},
		backupfixture.BackupDeleteKind: {mcpDeleteTool, ownerDeleteArgs},
	}
	for _, s := range backupfixture.SignInScenarios() {
		t.Run(s.Name, func(t *testing.T) {
			prepared := s.Prepare(t)
			previous := watchReport
			watchReport = func(report io.Writer) io.Writer { return prepared.Report(s, report) }
			t.Cleanup(func() { watchReport = previous })
			e := NewCommandExecutor(backupfixture.Manifest(), prepared.Conductor.URL)
			result, err := e.Execute(calls[s.Kind].tool, calls[s.Kind].args())
			s.Check(t, prepared, toolText(result, err), err != nil)
		})
	}
}

// The account in the path comes from the config that also signs the request. A second read of
// the saved config could take the account of another shell.
func TestMCPRequestPathAndCredentialComeFromOneConfig(t *testing.T) {
	c, e := newMCPBackupFixture(t)
	t.Setenv("RUNOS_ACCOUNT_ID", "")
	loaded := &config.Config{AccountID: "loaded"}
	cmdDef := manifestCommandForTool(e.manifest, mcpDeleteTool)

	url, err := e.buildEndpointWithCID(cmdDef.Endpoint, map[string]any{"integrationId": "intg1"}, cmdDef, loaded, "")

	if err != nil || !strings.HasPrefix(url, c.URL+"/loaded/") {
		t.Errorf("url = %q, err = %v, want the account of the given config", url, err)
	}
}
