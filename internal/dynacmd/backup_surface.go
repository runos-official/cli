package dynacmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/runos-official/cli/internal/config"
	"github.com/runos-official/cli/internal/manifest"
	"github.com/runos-official/cli/internal/output"
)

// The routes of the backup file contract. The CLI finds the manifest command of a route and
// holds no command name of its own.
const (
	backupDeleteEndpoint       = "/:aid/integrations/:integrationId/backup-files/delete"
	backupDeletionReadEndpoint = "/:aid/integrations/:integrationId/backup-deletions/:deletionId"
)

// deleteBackupsInput is the input of an owner delete that asks for its backup files too.
const deleteBackupsInput = "deleteBackups"

// BackupSurface is how one surface, the command line or MCP, sends a manifest command and
// names a command for the person or agent who reads the output.
type BackupSurface interface {
	// Send sends one manifest command with its inputs and returns the response body.
	Send(cmdDef manifest.Command, inputs map[string]any) ([]byte, error)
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
}

// backupsRequested reports whether the inputs of a call ask to delete the backup files with
// their owner.
func backupsRequested(inputs map[string]any) bool {
	switch value := inputs[deleteBackupsInput].(type) {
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

// declaresInput reports whether cmdDef declares an input with this name.
func declaresInput(cmdDef manifest.Command, name string) bool {
	if cmdDef.Input == nil {
		return false
	}
	for _, field := range cmdDef.Input.Fields {
		if field.Name == name {
			return true
		}
	}
	return false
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

// Send dispatches the command on the same path as a typed command. The routes of the backup
// contract are account-scoped, so no cluster is named.
func (s cliBackupSurface) Send(cmdDef manifest.Command, inputs map[string]any) ([]byte, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, fmt.Errorf("failed to load config: %w", err)
	}
	token, err := s.executor.getAuthToken(cfg)
	if err != nil {
		return nil, fmt.Errorf("authentication required: run 'runos login' first (%w)", err)
	}
	body, _, err := s.executor.dispatch(cmdDef, nil, inputs, "", cfg, token)
	return body, err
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
