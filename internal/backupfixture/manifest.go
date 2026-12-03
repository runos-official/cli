// Package backupfixture holds the test double of the Conductor backup file contract: the
// manifest commands that list and delete backup files, and a loopback server that answers
// them. Test support only. internal/output, internal/dynacmd, internal/mcp and cmd import it
// from their tests, so that one copy of the contract serves all four. Every id and name is
// invented.
package backupfixture

import (
	"net/http"

	"github.com/runos-official/cli/internal/manifest"
)

// Invented ids that the fixtures share.
const (
	AccountID     = "acct1"
	ClusterID     = "abc123"
	IntegrationID = "intg1"
	ServiceID     = "ab123"
	ServiceOSID   = "postgresql-ab123"

	DeleteJobID  = "11111111-1111-4111-8111-111111111111"
	SecondJobID  = "22222222-2222-4222-8222-222222222222"
	ServiceJobID = "33333333-3333-4333-8333-333333333333"
)

// Manifest returns the commands of the contract, as Conductor declares them. Each call
// returns a new value, because the command builder edits the manifest that it gets.
func Manifest() *manifest.Manifest {
	integration := manifest.Field{Name: "integrationId", Type: "string", Positional: true, Required: true}
	cursor := manifest.Field{Name: "cursor", Type: "string"}
	owner := []manifest.Field{{Name: "ownerKind", Type: "string"}, {Name: "ownerId", Type: "string"}}
	deleteBackups := manifest.Field{Name: "deleteBackups", Type: "boolean", Default: false}
	object := func(names ...string) *manifest.Output {
		fields := make([]manifest.OutputField, 0, len(names))
		for _, name := range names {
			fields = append(fields, manifest.OutputField{Name: name})
		}
		return &manifest.Output{Type: "object", Fields: fields}
	}
	return &manifest.Manifest{Version: "1.0.0", Commands: []manifest.Command{
		{
			Command: "integrations/backup-owners", Method: http.MethodGet, MCP: []string{"read"},
			Endpoint: "/:aid/integrations/:integrationId/backup-owners",
			Input:    &manifest.Input{Fields: []manifest.Field{integration, cursor}},
			Output:   object("owners", "nextCursor", "warnings", "notices"),
		},
		{
			Command: "integrations/backup-files", Method: http.MethodGet, MCP: []string{"read"},
			Endpoint: "/:aid/integrations/:integrationId/backup-files",
			Input:    &manifest.Input{Fields: []manifest.Field{integration, owner[0], owner[1], cursor}},
			Output:   object("files", "nextCursor", "warnings", "notices"),
		},
		{
			Command: "integrations/backup-files/delete", Method: http.MethodPost, MCP: []string{"write"},
			Endpoint: "/:aid/integrations/:integrationId/backup-files/delete",
			Input: &manifest.Input{Fields: []manifest.Field{
				integration, {Name: "key", Type: "string"}, owner[0], owner[1], {Name: "trigger", Type: "string"},
			}},
			Output: object("deletionId", "jobId"),
		},
		{
			Command: "integrations/backup-deletions/show", Method: http.MethodGet, MCP: []string{"read"},
			Endpoint: "/:aid/integrations/:integrationId/backup-deletions/:deletionId",
			Input: &manifest.Input{Fields: []manifest.Field{
				integration, {Name: "deletionId", Type: "string", Positional: true, Required: true}, cursor,
			}},
			Output: object("deletionId", "state", "complete", "results", "nextCursor"),
		},
		{
			Command: "clusters/delete", Method: http.MethodDelete, MCP: []string{"write"},
			Endpoint: "/:aid/clusters/:cid",
			Input: &manifest.Input{Fields: []manifest.Field{
				{Name: "cid", Type: "string", Positional: true, Required: true}, deleteBackups,
			}},
		},
		{
			Command: "services/postgresql/{id}/delete", Method: http.MethodDelete, MCP: []string{"write"},
			Endpoint: "/:aid/:cid/services/postgresql/:id",
			Input: &manifest.Input{Fields: []manifest.Field{
				{Name: "id", Type: "string", Positional: true, Required: true}, deleteBackups,
			}},
			Output: object("jobId"),
		},
	}}
}
