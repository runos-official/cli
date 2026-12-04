package dynacmd

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/runos-official/cli/internal/jobs"
	"github.com/runos-official/cli/internal/output"
)

// The steps that complete a confirmed delete after its answer. The command line and the MCP
// executor share them, so the two surfaces judge a delete the same way.

// Completes reports whether a delete call, with its inputs and its answer, has steps that
// Complete runs. An empty respBody is an answer without a body.
func Completes(inputs map[string]any, respBody []byte) bool {
	return isOwnerAnswer(inputs, respBody) || needsFollow(inputs, respBody)
}

// Complete runs every step after the answer of a confirmed delete, waiting for each job: the
// second step of a cluster delete, or the follow of an answered job and what it leads to.
// Call it only when Completes is true and the user confirmed the call. ctx bounds the wait.
func (r BackupReporter) Complete(ctx context.Context, inputs map[string]any, respBody []byte) error {
	if isOwnerAnswer(inputs, respBody) {
		return r.finishOwnerAnswer(ctx, respBody)
	}
	job, followErr := r.follow(ctx, jobIDOf(respBody))
	return r.finishFollow(ctx, job, followErr, inputs, respBody)
}

// needsFollow reports whether an answer is a job that a delete of backup files depends on: an
// accepted backup delete, or an owner delete that asked for its backup files.
func needsFollow(inputs map[string]any, respBody []byte) bool {
	if _, ok := parseAcceptedDelete(respBody); ok {
		return true
	}
	return backupsRequested(inputs) && responseHasJobID(respBody)
}

// isOwnerAnswer reports whether an answer completes an owner delete that asked for its backup
// files without a job: a backupOwners list, or no body at all.
func isOwnerAnswer(inputs map[string]any, respBody []byte) bool {
	if !backupsRequested(inputs) {
		return false
	}
	_, listed := ParseBackupOwners(respBody)
	return listed || len(bytes.TrimSpace(respBody)) == 0
}

// finishOwnerAnswer runs the second step after a synchronous owner delete.
func (r BackupReporter) finishOwnerAnswer(ctx context.Context, respBody []byte) error {
	list, listed := ParseBackupOwners(respBody)
	if !listed {
		return errors.New("the delete request succeeded, but RunOS answered no list of backup owners, so this command deleted no backup file; list the backup files of your object storage integrations to see what remains")
	}
	// Only a cluster delete answers its list at once, and it says that the cluster is gone.
	if list.ClusterDeleted != true {
		return errors.New("the answer holds backup owners but does not say that the cluster is deleted, so this command deleted no backup file")
	}
	fmt.Fprintln(r.Out, "The cluster is deleted.")
	return r.deleteOwners(ctx, list, clusterDeleteTrigger, "cluster", nil)
}

// finishFollow completes a followed job of a confirmed delete. job and followErr are the
// result of the follow, inputs and respBody are the call that answered the job. A job without
// the backup fields, from a call that did not ask for backup files, returns followErr as it is.
func (r BackupReporter) finishFollow(ctx context.Context, job *jobs.JobStatus, followErr error, inputs map[string]any, respBody []byte) error {
	if job == nil || !job.IsTerminal() {
		if moved := movedSignIn(followErr); moved != nil {
			r.printStopped(moved, inputs, respBody)
			return followErr
		}
		r.printPending(inputs, respBody)
		return followErr
	}
	if handled, err := r.Deletion(job); handled {
		if err != nil {
			return err
		}
		return followErr
	}
	if !backupsRequested(inputs) {
		return followErr
	}
	if job.Status != "completed" {
		fmt.Fprintln(r.Out, "No delete of backup files was sent, because the delete job did not complete.")
		return followErr
	}
	list, listed := ParseBackupOwners(job.RawResult)
	if !listed {
		return errors.New("the delete job completed, but its result names no backup owners, so this command deleted no backup file")
	}
	if err := r.deleteOwners(ctx, list, serviceDeleteTrigger, "service", movedSignIn(followErr)); err != nil {
		return err
	}
	return followErr
}

// printPending prints what remains to be done for an answered job that nothing has followed to
// its end: the commands of an accepted backup delete, or how to reach the second step of a
// service delete. It prints nothing for every other answer.
func (r BackupReporter) printPending(inputs map[string]any, respBody []byte) {
	if accepted, ok := parseAcceptedDelete(respBody); ok {
		integrationID, _ := inputs["integrationId"].(string)
		r.printAccepted(accepted, strings.TrimSpace(integrationID))
		return
	}
	if !backupsRequested(inputs) {
		return
	}
	jobID := jobIDOf(respBody)
	if jobID == "" {
		fmt.Fprintln(r.Out, "RunOS answered no job to follow. This command has deleted no backup file.")
		return
	}
	fmt.Fprintf(r.Out, "The delete job deletes the service. This command has deleted no backup file.\nFollow the job: %s\nWhen the job completes, that follow prints the delete command for each backup owner.\n",
		r.Surface.FollowText(output.Printable(jobID)))
}
