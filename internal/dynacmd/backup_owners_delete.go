package dynacmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/runos-official/cli/internal/manifest"
	"github.com/runos-official/cli/internal/output"
)

// The trigger words of a delete by owner. Conductor records them in the audit event only.
const (
	clusterDeleteTrigger = "cluster_delete"
	serviceDeleteTrigger = "service_delete"
)

// BackupOwnersList is the part of a cluster delete answer, or of a service delete job result,
// that names what the second step deletes.
type BackupOwnersList struct {
	// ClusterDeleted is set by a cluster delete answer only.
	ClusterDeleted any                  `json:"clusterDeleted"`
	BackupOwners   []output.BackupOwner `json:"backupOwners"`
	NotManaged     []string             `json:"notManaged"`
}

// ParseBackupOwners reads a backupOwners list. It reports false when raw holds none. An empty
// list is a list: RunOS found no backup file.
func ParseBackupOwners(raw []byte) (BackupOwnersList, bool) {
	var list BackupOwnersList
	if json.Unmarshal(raw, &list) != nil {
		return BackupOwnersList{}, false
	}
	return list, list.BackupOwners != nil
}

// deleteOwners runs the second step of an owner delete that asked for its backup files: one
// delete by owner for each entry, each followed and reported. Call it only for an invocation
// that carried deleteBackups=true and that the user confirmed. It asks no second time.
// owner names what is already deleted. ctx bounds the follows.
//
// A saved sign-in that left the confirmation ends the run: no later delete is sent, also when
// the sign-in is the confirmed one again by then. seen is the move that the follow of the
// owner delete job met, or nil.
func (r BackupReporter) deleteOwners(ctx context.Context, list BackupOwnersList, trigger, owner string, seen *AccountMovedError) error {
	cmdDef, found := r.deleteCommand()
	moved := seen
	if moved == nil {
		moved = r.movedNow()
	}
	// A command that is printed after a move would run with the new sign-in, so none is.
	output.RenderBackupOwners(r.Out, r.ownerLines(list, cmdDef, found && moved == nil, trigger))
	output.RenderNotManaged(r.Out, list.NotManaged)
	total := len(list.BackupOwners)
	if total == 0 {
		return nil
	}
	if moved != nil {
		return r.stopOwners(moved, list.BackupOwners, total, 0, false, owner)
	}
	if found {
		fmt.Fprintln(r.Out, "Sending one delete for each owner now. If this stops early, run the delete commands above.")
	}
	incomplete := 0
	for i, entry := range list.BackupOwners {
		// The wait of an MCP tool has a limit, and no permanent delete starts after it (FCR 3313).
		if found && ctx.Err() != nil {
			return r.stopLate(list.BackupOwners[i:], total, incomplete, owner)
		}
		fmt.Fprintf(r.Out, "\n[%d/%d] Backup files of %s %s in integration %s\n", i+1, len(list.BackupOwners),
			output.Printable(entry.OwnerKind), output.Printable(entry.OwnerID), output.Printable(entry.IntegrationID))
		sent := false
		err := errors.New("this command list has no backup delete command. Run `runos manifest update`, then delete the files by owner")
		if found {
			sent, moved, err = r.deleteOwner(ctx, cmdDef, entry, trigger)
		}
		if err != nil {
			fmt.Fprintln(r.Out, err)
			incomplete++
		}
		if moved == nil {
			continue
		}
		unsent := list.BackupOwners[i:]
		if sent {
			unsent = unsent[1:]
		}
		// With no delete left to send, the verdicts of the sent deletes stand.
		if len(unsent) > 0 {
			return r.stopOwners(moved, unsent, total, incomplete, true, owner)
		}
	}
	if incomplete > 0 {
		return fmt.Errorf("the %s is deleted, but %d of %d backup deletions did not complete; the files that remain stay listed, and you can delete them by owner",
			owner, incomplete, len(list.BackupOwners))
	}
	return nil
}

// stopLate reports the owners whose delete was not sent because the wait ended first. The printed
// delete commands stay right: they delete the rest.
func (r BackupReporter) stopLate(unsent []output.BackupOwner, total, incomplete int, owner string) error {
	fmt.Fprint(r.Out, "\nThe wait of this delete ended. No further delete of backup files was sent.\n")
	r.printUnsent(unsent)
	fmt.Fprintln(r.Out, "To delete them, run the delete command of each of these owners above.")
	return fmt.Errorf("the %s is deleted, but the wait ended before %d of %d backup deletes were sent%s; the files of those owners stay",
		owner, len(unsent), total, sentIncomplete(incomplete))
}

// PrintOwners prints the second step of a service delete as commands, and sends nothing. A
// follow of a job carries no confirmation, so only the confirmed invocation sends deletes.
func (r BackupReporter) PrintOwners(list BackupOwnersList, jobID string) {
	cmdDef, found := r.deleteCommand()
	fmt.Fprintln(r.Out)
	output.RenderBackupOwners(r.Out, r.ownerLines(list, cmdDef, found, serviceDeleteTrigger))
	output.RenderNotManaged(r.Out, list.NotManaged)
	switch {
	case len(list.BackupOwners) == 0:
	case found:
		fmt.Fprintln(r.Out, "This command deletes no backup file. To delete the files, run the delete command of each owner.")
	default:
		fmt.Fprintf(r.Out, "This command deletes no backup file, and its command list has no backup delete command. Run `runos manifest update`, then run %s again.\n",
			r.Surface.FollowText(jobID))
	}
}

func (r BackupReporter) ownerLines(list BackupOwnersList, cmdDef manifest.Command, found bool, trigger string) []output.BackupOwnerLine {
	lines := make([]output.BackupOwnerLine, 0, len(list.BackupOwners))
	for _, entry := range list.BackupOwners {
		line := output.BackupOwnerLine{Owner: entry}
		if found && namesItsOwner(entry) {
			line.Command = r.Surface.CommandText(cmdDef, ownerInputs(cmdDef, entry, trigger))
		}
		lines = append(lines, line)
	}
	return lines
}

func namesItsOwner(entry output.BackupOwner) bool {
	return entry.IntegrationID != "" && entry.OwnerKind != "" && entry.OwnerID != ""
}

func ownerInputs(cmdDef manifest.Command, entry output.BackupOwner, trigger string) map[string]any {
	inputs := map[string]any{"integrationId": entry.IntegrationID, "ownerKind": entry.OwnerKind, "ownerId": entry.OwnerID}
	if _, declared := bodyFileFieldTypes(cmdDef)["trigger"]; declared {
		inputs["trigger"] = trigger
	}
	return inputs
}

// deleteOwner sends one delete by owner, follows its job and reports its deletion. moved is
// the change of the saved sign-in that the send, the follow or a read of the result met, and
// sent says whether the delete went out. The caller sends no delete after a move.
func (r BackupReporter) deleteOwner(ctx context.Context, cmdDef manifest.Command, entry output.BackupOwner, trigger string) (sent bool, moved *AccountMovedError, err error) {
	if !namesItsOwner(entry) {
		return false, nil, errors.New("the entry does not name its integration and owner, so no delete is sent for it")
	}
	body, err := r.Surface.Send(cmdDef, ownerInputs(cmdDef, entry, trigger), r.Confirmed)
	if err != nil {
		if moved = movedSignIn(err); moved != nil {
			return false, moved, nil
		}
		return false, nil, fmt.Errorf("the delete request failed: %s", refusalText(err))
	}
	accepted, ok := parseAcceptedDelete(body)
	if !ok {
		return true, nil, fmt.Errorf("the delete answer names no deletion and job: %s", output.Printable(string(body)))
	}
	fmt.Fprintf(r.Out, "Backup deletion %s is queued as job %s.\n",
		output.Printable(accepted.DeletionID), output.Printable(accepted.JobID))
	job, followErr := r.follow(ctx, accepted.JobID)
	moved = movedSignIn(followErr)
	if job == nil || !job.IsTerminal() {
		if moved != nil {
			r.printUnfollowed(moved, accepted, entry.IntegrationID)
		} else {
			r.printAccepted(accepted, entry.IntegrationID)
		}
		return true, moved, fmt.Errorf("the job of deletion %s was not followed to its end: %w", output.Printable(accepted.DeletionID), followErr)
	}
	locator, ok := backupLocator(job)
	if !ok {
		locator = output.BackupDeletion{DeletionID: accepted.DeletionID, IntegrationID: entry.IntegrationID}
	}
	// A follow can end with the job in its final state and still have met a move.
	readMoved, err := r.reportDeletion(job, locator)
	if moved == nil {
		moved = readMoved
	} else if readMoved == nil {
		fmt.Fprintln(r.Out, moved.sentence())
	}
	return true, moved, err
}

// acceptedDelete is the answer of a delete request: every delete is a job.
type acceptedDelete struct {
	DeletionID string `json:"deletionId"`
	JobID      string `json:"jobId"`
}

func parseAcceptedDelete(body []byte) (acceptedDelete, bool) {
	var accepted acceptedDelete
	if json.Unmarshal(body, &accepted) != nil {
		return acceptedDelete{}, false
	}
	return accepted, accepted.DeletionID != "" && accepted.JobID != ""
}

// printAccepted prints the two ids of an accepted delete and the commands that follow its job
// and read its result.
func (r BackupReporter) printAccepted(accepted acceptedDelete, integrationID string) {
	read := ""
	if cmdDef, ok := r.deletionReadCommand(); ok && integrationID != "" {
		read = r.Surface.CommandText(cmdDef, map[string]any{"integrationId": integrationID, "deletionId": accepted.DeletionID})
	}
	output.RenderAcceptedBackupDelete(r.Out, accepted.DeletionID, accepted.JobID, r.Surface.FollowText(accepted.JobID), read)
}
