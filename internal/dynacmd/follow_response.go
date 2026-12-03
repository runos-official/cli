package dynacmd

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/runos-official/cli/internal/jobs"
	"github.com/runos-official/cli/internal/manifest"
	"github.com/runos-official/cli/internal/output"
	"github.com/spf13/cobra"
)

// responseHasJobID reports whether a response body carries a non-empty jobId, so
// --follow only engages on genuinely async responses. Some commands are
// conditionally async (e.g. nodes/delete returns a jobId only with
// --delete-cloud-instance) and otherwise return a synchronous result with no
// job; following those would fail on a missing jobId for a call that succeeded.
func responseHasJobID(respBody []byte) bool {
	return jobIDOf(respBody) != ""
}

// jobIDOf returns the jobId of a response body, or "".
func jobIDOf(respBody []byte) string {
	var r map[string]any
	if err := json.Unmarshal(respBody, &r); err != nil {
		return ""
	}
	id, _ := r["jobId"].(string)
	return id
}

// followProgressWriter picks where `--follow` progress lines go.
//
// Text mode: stdout. The progress IS the output of a followed command, so
// sending it to stderr made `runos vms create --follow > log` write an
// empty log and put the only useful text on the terminal (review 2 item
// 17). JSON mode: stderr, so stdout stays one parseable document for a
// caller piping into jq (goal 19 A3 / B11).
func followProgressWriter(cmd *cobra.Command, jsonOutput bool) io.Writer {
	if jsonOutput {
		return cmd.ErrOrStderr()
	}
	return cmd.OutOrStdout()
}

// followJob polls the job named in respBody until it terminates,
// writing one progress line per state change to progress, and returns the
// final job status.
//
// progress is a parameter rather than os.Stdout because the destination
// depends on the output mode; see followProgressWriter.
func (e *Executor) followJob(respBody []byte, progress io.Writer) (*jobs.JobStatus, error) {
	// Extract jobId from response
	var response map[string]any
	if err := json.Unmarshal(respBody, &response); err != nil {
		return nil, fmt.Errorf("failed to parse response: %w", err)
	}

	jobID, ok := response["jobId"].(string)
	if !ok {
		return nil, fmt.Errorf("response does not contain jobId")
	}

	return jobs.FollowJobToWriter(context.Background(), jobID, progress)
}

// followResponse follows the job of a `--follow` answer, then completes a delete of backup
// files when the answer or the job asks for one.
func (e *Executor) followResponse(cmd *cobra.Command, inputs map[string]any, respBody []byte, jsonOutput bool) error {
	progress := followProgressWriter(cmd, jsonOutput)
	job, followErr := e.followJob(respBody, progress)
	return e.BackupReporter(e.manifest, progress).finishFollow(context.Background(), job, followErr, inputs, respBody)
}

// finishOwnerAnswer handles the answer of an owner delete that asked for its backup files and
// needs no job: it runs the second step. It reports false for every other answer. With
// --json, stdout keeps the answer as its one document and the report goes to stderr.
func (e *Executor) finishOwnerAnswer(cmd *cobra.Command, cmdDef manifest.Command, inputs map[string]any, respBody []byte, jsonOutput bool) (bool, error) {
	if !isOwnerAnswer(inputs, respBody) {
		return false, nil
	}
	if jsonOutput {
		if err := output.NewFormatter(true).Format(respBody, cmdDef.Output); err != nil {
			return true, err
		}
	}
	reporter := e.BackupReporter(e.manifest, followProgressWriter(cmd, jsonOutput))
	return true, reporter.finishOwnerAnswer(context.Background(), respBody)
}

// printAfterRender prints what a rendered answer leaves to do: the commands of a delete that
// nothing follows, and the command of the next page of a list.
func (e *Executor) printAfterRender(cmd *cobra.Command, args []string, cmdDef manifest.Command, inputs map[string]any, respBody []byte, jsonOutput bool) {
	// A read starts no job and deletes nothing, whatever its answer holds.
	if !strings.EqualFold(cmdDef.Method, http.MethodGet) {
		e.BackupReporter(e.manifest, followProgressWriter(cmd, jsonOutput)).printPending(inputs, respBody)
	}
	if !jsonOutput {
		printNextPage(cmd.OutOrStdout(), cmd, args, cmdDef, inputs, respBody)
	}
}

// renderFollowResponse prints the dispatch response before `--follow`
// starts polling.
//
// Pre-fix the follow branch returned straight into the poll loop, so the
// response body was never rendered at all. Every id an async create
// returns (vmid, sid, gid, imgid) was lost, and `--json` was silently
// ignored: the caller got progress text on stdout and nothing to parse.
// Regression target: goal 19 A3 / goal 21 B11.
func renderFollowResponse(cmdDef manifest.Command, respBody []byte, jsonOutput bool) error {
	if err := GuardCredentialResponse(cmdDef, respBody); err != nil {
		return err
	}
	return output.NewFormatter(jsonOutput).Format(respBody, cmdDef.Output)
}
