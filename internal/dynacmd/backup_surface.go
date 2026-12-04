package dynacmd

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/runos-official/cli/internal/manifest"
	"github.com/runos-official/cli/internal/output"
)

// The routes of the backup file contract. The CLI finds the manifest command of a route and
// holds no command name of its own.
const (
	backupDeleteEndpoint       = "/:aid/integrations/:integrationId/backup-files/delete"
	backupDeletionReadEndpoint = "/:aid/integrations/:integrationId/backup-deletions/:deletionId"
)

// BackupSurface is how one surface, the command line or MCP, sends a manifest command and
// names a command for the person or agent who reads the output.
type BackupSurface interface {
	// Send sends one manifest command with its inputs and returns the response body. It
	// returns an AccountMovedError, and sends nothing, when the saved sign-in left confirmed.
	Send(cmdDef manifest.Command, inputs map[string]any, confirmed Destination) ([]byte, error)
	// CommandText names the command with these inputs.
	CommandText(cmdDef manifest.Command, inputs map[string]any) string
	// FollowText names the follow of a job.
	FollowText(jobID string) string
}

// BackupReporter reports deletes of backup files and runs the second step of an owner delete.
// The renderer and the exit rule key on the response fields backupDelete and backupOwners.
type BackupReporter struct {
	// Manifest is the command list. It can be nil when none is cached.
	Manifest *manifest.Manifest
	Surface  BackupSurface
	Out      io.Writer
	// Confirmed is the destination of the confirmed request. Every delete by owner, read of a
	// deletion and follow stays with its account and API address. The zero value, of a follow
	// that no confirmation covers, binds nothing.
	Confirmed Destination
}

// backupsRequested reports whether the inputs of a call ask to delete the backup files with
// their owner, through the input deleteBackups of an owner delete.
func backupsRequested(inputs map[string]any) bool {
	switch value := inputs["deleteBackups"].(type) {
	case bool:
		return value
	case string:
		return strings.EqualFold(value, "true")
	}
	return false
}

// backupCommand returns the manifest command with this method and route.
func (r BackupReporter) backupCommand(method, endpoint string) (manifest.Command, bool) {
	if r.Manifest != nil {
		for _, c := range r.Manifest.Commands {
			if strings.EqualFold(c.Method, method) && placeholderRegex.ReplaceAllString(c.Endpoint, ":$1") == endpoint {
				return c, true
			}
		}
	}
	return manifest.Command{}, false
}

func (r BackupReporter) deleteCommand() (manifest.Command, bool) {
	return r.backupCommand(http.MethodPost, backupDeleteEndpoint)
}

func (r BackupReporter) deletionReadCommand() (manifest.Command, bool) {
	return r.backupCommand(http.MethodGet, backupDeletionReadEndpoint)
}

// refusalText renders a refused request with the reason of the server and its code.
func refusalText(err error) string {
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		return err.Error()
	}
	var refusal struct {
		Reason     string `json:"reason"`
		ReasonCode string `json:"reasonCode"`
	}
	text := apiErr.Error()
	if json.Unmarshal(apiErr.Body, &refusal) != nil || refusal.ReasonCode == "" {
		return text
	}
	if refusal.Reason != "" && !strings.Contains(text, refusal.Reason) {
		text += ": " + refusal.Reason
	}
	return text + " [" + refusal.ReasonCode + "]"
}

// BackupReporter returns the reporter of the command line: it sends through this executor and
// names commands as a person types them.
func (e *Executor) BackupReporter(m *manifest.Manifest, out io.Writer) BackupReporter {
	return BackupReporter{Manifest: m, Surface: cliBackupSurface{e}, Out: out}
}

// withManifest gives the executor the command list that its commands were built from.
func (e *Executor) withManifest(m *manifest.Manifest) *Executor {
	if e != nil {
		e.manifest = m
	}
	return e
}

type cliBackupSurface struct{ executor *Executor }

// Send dispatches the command on the same path as a typed command.
func (s cliBackupSurface) Send(cmdDef manifest.Command, inputs map[string]any, confirmed Destination) ([]byte, error) {
	return s.executor.executeWithInput(cmdDef, nil, inputs, "", requestOptions{confirmed: confirmed})
}

// CommandText builds the typed form of a command, with every server value quoted for a shell.
func (s cliBackupSurface) CommandText(cmdDef manifest.Command, inputs map[string]any) string {
	words := append([]string{"runos"}, strings.Fields(destructiveVerb(displayPathFor(canonicalCLIPathFor(cmdDef.Command))))...)
	var flags []string
	if cmdDef.Input != nil {
		for _, field := range cmdDef.Input.Fields {
			value, ok := inputs[field.Name]
			if !ok {
				continue
			}
			quoted := output.ShellArgument(QueryParamValue(value))
			if field.Positional {
				words = append(words, quoted)
			} else {
				flags = append(flags, "--"+flagNameFor(field.Name), quoted)
			}
		}
	}
	// A delete answers a job, and the person needs its result.
	if hasJobIdOutput(cmdDef) {
		flags = append(flags, "--follow")
	}
	return strings.Join(append(words, flags...), " ")
}

// FollowText is the follow command of one job.
func (s cliBackupSurface) FollowText(jobID string) string {
	return "runos follow " + output.ShellArgument(jobID)
}
