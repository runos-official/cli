package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"strings"
	"time"

	"github.com/runos-official/cli/internal/dynacmd"
	"github.com/runos-official/cli/internal/manifest"
)

// backupWaitLimit bounds the whole wait of one delete tool, the same bound as jobs_follow. A
// var so that a test can shorten it; production code never reassigns it.
var backupWaitLimit = 10 * time.Minute

// Execute runs a tool by name: it sends the request of the manifest command, then completes a
// delete of backup files. A backup delete waits for its job and reports the deletion. A
// cluster delete or a service delete that asked for its backup files deletes them by owner. A
// delete that is not complete is a tool error that carries the whole report.
func (e *CommandExecutor) Execute(toolName string, args map[string]any) (string, error) {
	cmdDef := manifestCommandForTool(e.manifest, toolName)
	if cmdDef == nil {
		return "", fmt.Errorf("unknown command: %s", toolName)
	}
	var sent dynacmd.Destination
	result, err := e.call(cmdDef, args, dynacmd.Destination{}, &sent)
	if err != nil {
		return result, err
	}
	return e.completeBackupDelete(*cmdDef, args, result, sent)
}

// completeBackupDelete runs what follows a confirmed delete. sent is where its request went,
// and every later request stays with that account and API address.
func (e *CommandExecutor) completeBackupDelete(cmdDef manifest.Command, args map[string]any, result string, sent dynacmd.Destination) (string, error) {
	// Only a confirmed write goes on. call refuses an unconfirmed destructive command before
	// any request, and this keeps the second step behind the same word.
	if confirmed, _ := args[confirmArgName].(bool); !confirmed || strings.EqualFold(cmdDef.Method, http.MethodGet) {
		return result, nil
	}
	// A response without a body reads as a sentence here, which is not JSON.
	body := []byte(result)
	if !json.Valid(body) {
		body = nil
	}
	if !dynacmd.Completes(args, body) {
		return result, nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), backupWaitLimit)
	defer cancel()
	var report bytes.Buffer
	reporter := dynacmd.BackupReporter{Manifest: e.manifest, Surface: mcpBackupSurface{e}, Out: watchReport(&report), Confirmed: sent}
	err := reporter.Complete(ctx, args, body)
	text := result + "\n\n" + report.String()
	if err != nil {
		return "", errors.New(text + "\n" + err.Error())
	}
	return text, nil
}

// mcpBackupSurface sends the commands of the second step through the executor of the tool
// call, and names them as tools.
type mcpBackupSurface struct{ executor *CommandExecutor }

// Send runs one manifest command. A delete by owner is part of the owner delete that the user
// confirmed, so it carries that confirmation.
func (s mcpBackupSurface) Send(cmdDef manifest.Command, inputs map[string]any, confirmed dynacmd.Destination) ([]byte, error) {
	args := maps.Clone(inputs)
	if dynacmd.IsDestructiveCommand(cmdDef) {
		args[confirmArgName] = true
	}
	result, err := s.executor.call(&cmdDef, args, confirmed, nil)
	return []byte(result), err
}

// CommandText names the tool of a command with its arguments.
func (s mcpBackupSurface) CommandText(cmdDef manifest.Command, inputs map[string]any) string {
	arguments, err := json.Marshal(inputs)
	if err != nil {
		arguments = []byte("{}")
	}
	text := fmt.Sprintf("tool %s with %s", manifestToolName(cmdDef.Command), arguments)
	if dynacmd.IsDestructiveCommand(cmdDef) {
		text += " and confirm=true, after the user agrees"
	}
	return text
}

// FollowText names the follow tool of one job.
func (s mcpBackupSurface) FollowText(jobID string) string {
	return fmt.Sprintf("tool jobs_follow with {\"job_id\":%q}", jobID)
}
