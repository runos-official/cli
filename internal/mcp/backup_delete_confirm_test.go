package mcp

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/runos-official/cli/internal/config"
	"github.com/runos-official/cli/internal/manifest"
)

// The delete tools that destroy backup files keep the confirm=true guard of every
// destructive command. These tests pin that guard for the shapes of the backup delete
// contract.

var mcpDeleteBackups = manifest.Field{Name: "deleteBackups", Type: "boolean", Default: false}

func mcpOwnerDelete(command, endpoint string, fields ...manifest.Field) manifest.Command {
	return manifest.Command{
		Command:  command,
		Endpoint: endpoint,
		Method:   http.MethodDelete,
		MCP:      []string{"write"},
		Input:    &manifest.Input{Fields: fields},
	}
}

func TestBackupDeletingToolsNeedConfirm(t *testing.T) {
	cid := manifest.Field{Name: "cid", Type: "string", Positional: true, Required: true}
	id := manifest.Field{Name: "id", Type: "string", Positional: true, Required: true}
	clustersFlagShape := mcpOwnerDelete("clusters/delete", "/:aid/clusters/:cid", cid)
	clustersFlagShape.Input.Flags = []manifest.Flag{{Name: "deleteBackups"}}
	backupFiles := manifest.Command{
		Command:  "integrations/{integrationId}/backup-files/delete",
		Endpoint: "/:aid/integrations/:integrationId/backup-files/delete",
		Method:   http.MethodPost,
		MCP:      []string{"write"},
		Input: &manifest.Input{Fields: []manifest.Field{
			{Name: "integrationId", Type: "string", Positional: true, Required: true},
			{Name: "key", Type: "string"},
			{Name: "ownerKind", Type: "string"},
			{Name: "ownerId", Type: "string"},
		}},
	}

	cases := []struct {
		name string
		cmd  manifest.Command
		tool string
		args map[string]any
		want string
	}{
		{
			name: "cluster delete with the option",
			cmd:  mcpOwnerDelete("clusters/delete", "/:aid/clusters/:cid", cid, mcpDeleteBackups),
			tool: "clusters_delete",
			args: map[string]any{"cid": "abc", "deleteBackups": true},
			want: "DELETE /acct1/clusters/abc?deleteBackups=true ",
		},
		{
			name: "cluster delete with the option as a flag",
			cmd:  clustersFlagShape,
			tool: "clusters_delete",
			args: map[string]any{"cid": "abc", "deleteBackups": true},
			want: "DELETE /acct1/clusters/abc?deleteBackups=true ",
		},
		{
			name: "service delete with the option",
			cmd:  mcpOwnerDelete("services/postgresql/{id}/delete", "/:aid/:cid/services/postgresql/:id", id, mcpDeleteBackups),
			tool: "services_postgresql_delete",
			args: map[string]any{"id": "svc1", "cid": "abc", "deleteBackups": true},
			want: "DELETE /acct1/abc/services/postgresql/svc1?deleteBackups=true ",
		},
		{
			name: "service delete with a second input",
			cmd: mcpOwnerDelete("services/metal3/{id}/delete", "/:aid/:cid/services/metal3/:id", id,
				manifest.Field{Name: "acknowledgeHostRemoval", Type: "boolean", Default: false}, mcpDeleteBackups),
			tool: "services_metal3_delete",
			args: map[string]any{"id": "svc1", "cid": "abc", "deleteBackups": true},
			want: "DELETE /acct1/abc/services/metal3/svc1?acknowledgeHostRemoval=false&deleteBackups=true ",
		},
		{
			name: "backup delete by key",
			cmd:  backupFiles,
			tool: "integrations_backup-files_delete",
			args: map[string]any{"integrationId": "intg1", "key": "runos-backups/etcd-abc/a.db.gz"},
			want: `POST /acct1/integrations/intg1/backup-files/delete {"key":"runos-backups/etcd-abc/a.db.gz"}`,
		},
		{
			name: "backup delete by owner",
			cmd:  backupFiles,
			tool: "integrations_backup-files_delete",
			args: map[string]any{"integrationId": "intg1", "ownerKind": "cluster", "ownerId": "abc"},
			want: `POST /acct1/integrations/intg1/backup-files/delete {"ownerId":"abc","ownerKind":"cluster"}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var calls []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body)
				calls = append(calls, r.Method+" "+r.URL.RequestURI()+" "+string(body))
				_, _ = w.Write([]byte(`{}`))
			}))
			t.Cleanup(srv.Close)
			t.Setenv("HOME", t.TempDir())
			t.Setenv("RUNOS_API_KEY", "")
			t.Setenv("RUNOS_API_URL", "")
			t.Setenv("RUNOS_ACCOUNT_ID", "")
			t.Setenv("RUNOS_CLUSTER_ID", "")
			cfg := &config.Config{ConductorURL: srv.URL, AccountID: "acct1", APIKey: "test-token", DefaultClusterID: "dflt"}
			if err := cfg.Save(); err != nil {
				t.Fatalf("save the config: %v", err)
			}
			executor := NewCommandExecutor(&manifest.Manifest{Commands: []manifest.Command{tc.cmd}}, srv.URL)

			for _, confirm := range []any{nil, false, "true"} {
				args := map[string]any{}
				for k, v := range tc.args {
					args[k] = v
				}
				if confirm != nil {
					args[confirmArgName] = confirm
				}
				if _, err := executor.Execute(tc.tool, args); err == nil {
					t.Errorf("confirm=%#v: the call was accepted", confirm)
				}
			}
			if len(calls) != 0 {
				t.Fatalf("unconfirmed calls reached the server: %q", calls)
			}

			args := map[string]any{confirmArgName: true}
			for k, v := range tc.args {
				args[k] = v
			}
			if _, err := executor.Execute(tc.tool, args); err != nil {
				t.Fatalf("confirmed call: %v", err)
			}
			if len(calls) != 1 || calls[0] != tc.want {
				t.Errorf("requests = %q, want [%q]", calls, tc.want)
			}
		})
	}
}
