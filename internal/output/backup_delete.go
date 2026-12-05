package output

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"

	"github.com/runos-official/cli/internal/manifest"
)

// BackupDeletion is the read of one deletion of backup files. The job result of a deletion
// job carries a smaller form of it under backupDelete: the two ids from the creation of the
// job, and Complete, the counts and ReasonCode after the finish. A count that the server did
// not send stays nil.
type BackupDeletion struct {
	DeletionID    string      `json:"deletionId"`
	IntegrationID string      `json:"integrationId"`
	Trigger       string      `json:"trigger"`
	Owner         BackupOwner `json:"owner"`
	State         string      `json:"state"`
	// Complete is the verdict of the server. Only the JSON value true is a complete delete.
	Complete   any            `json:"complete"`
	Deleted    *int           `json:"deleted"`
	Refused    *int           `json:"refused"`
	Failed     *int           `json:"failed"`
	Skipped    *int           `json:"skipped"`
	ReasonCode string         `json:"reasonCode"`
	Reason     string         `json:"reason"`
	Results    []BackupResult `json:"results"`
	NextCursor string         `json:"nextCursor"`
}

// BackupResult is the outcome of one selected file of a deletion.
type BackupResult struct {
	Key        string `json:"key"`
	Outcome    string `json:"outcome"`
	ReasonCode string `json:"reasonCode"`
	Reason     string `json:"reason"`
}

// BackupOwner is the cluster or service that backup files belong to.
type BackupOwner struct {
	IntegrationID string `json:"integrationId"`
	OwnerKind     string `json:"ownerKind"`
	OwnerID       string `json:"ownerId"`
	OwnerName     string `json:"ownerName"`
	Kind          string `json:"kind"`
}

// BackupOwnerLine is one entry of a backupOwners list with the command that deletes its
// files. Command is empty when the caller knows no such command.
type BackupOwnerLine struct {
	Owner   BackupOwner
	Command string
}

// RenderBackupDeletion writes the head of a deletion read: what it deletes, its counts and
// the reason that concerns the whole deletion.
func RenderBackupDeletion(w io.Writer, d BackupDeletion) {
	writeDeletionTitle(w, d)
	if d.Owner.OwnerID != "" {
		owner := Printable(d.Owner.OwnerKind + " " + d.Owner.OwnerID)
		if d.Owner.OwnerName != "" {
			owner += " (" + Printable(d.Owner.OwnerName) + ")"
		}
		writeBackupField(w, "owner", owner)
	}
	writeBackupField(w, "trigger", Printable(d.Trigger))
	writeBackupField(w, "state", Printable(d.State))
	writeDeletionVerdict(w, d)
}

// formatBackupDeletion renders the answer of a command that reads a deletion, so that no key
// and no reason is cut there either. Every other response reports false.
func (f *Formatter) formatBackupDeletion(data []byte, _ *manifest.Output) (bool, error) {
	envelope, ok := decodeJSONObject(data)
	if !ok || stringValue(envelope["deletionId"]) == "" || stringValue(envelope["integrationId"]) == "" {
		return false, nil
	}
	var deletion BackupDeletion
	if _, listed := envelope["results"].([]any); !listed || json.Unmarshal(data, &deletion) != nil {
		return false, nil
	}
	RenderBackupDeletion(os.Stdout, deletion)
	RenderBackupResults(os.Stdout, deletion.Results)
	if deletion.NextCursor != "" {
		fmt.Println("More pages exist.")
	}
	writeAdditiveFields(os.Stdout, envelope, "", "deletionId", "integrationId", "trigger", "owner", "state",
		"complete", "deleted", "refused", "failed", "skipped", "reasonCode", "reason", "results", "nextCursor")
	return true, nil
}

// RenderBackupLocator writes what a job result alone says of a deletion. It holds no file.
func RenderBackupLocator(w io.Writer, d BackupDeletion) {
	writeDeletionTitle(w, d)
	writeDeletionVerdict(w, d)
}

func writeDeletionTitle(w io.Writer, d BackupDeletion) {
	fmt.Fprintf(w, "Backup deletion %s (integration %s)\n", Printable(d.DeletionID), Printable(d.IntegrationID))
}

func writeDeletionVerdict(w io.Writer, d BackupDeletion) {
	if d.Complete != nil {
		writeBackupField(w, "complete", yesNo(d.Complete == true))
	}
	for _, count := range []struct {
		label string
		value *int
	}{{"deleted", d.Deleted}, {"refused", d.Refused}, {"failed", d.Failed}, {"skipped", d.Skipped}} {
		if count.value != nil {
			writeBackupField(w, count.label, strconv.Itoa(*count.value))
		}
	}
	writeBackupField(w, "reason", reasonText(d.Reason, d.ReasonCode))
}

// RenderBackupResults writes one block for each file result, with the key alone on its line.
func RenderBackupResults(w io.Writer, results []BackupResult) {
	if len(results) > 0 {
		fmt.Fprintln(w, "Files:")
	}
	for _, r := range results {
		fmt.Fprintln(w, Printable(r.Key))
		writeBackupField(w, "outcome", Printable(r.Outcome))
		writeBackupField(w, "reason", reasonText(r.Reason, r.ReasonCode))
	}
}

// RenderBackupOwners writes the entries of a backupOwners list. An empty list means that
// RunOS found no backup file.
func RenderBackupOwners(w io.Writer, entries []BackupOwnerLine) {
	if len(entries) == 0 {
		fmt.Fprintln(w, "RunOS found no backup file.")
		return
	}
	fmt.Fprintln(w, "Backup owners with files:")
	for _, e := range entries {
		fmt.Fprintf(w, "  integration %s: %s %s (%s)\n", Printable(e.Owner.IntegrationID),
			Printable(e.Owner.OwnerKind), Printable(e.Owner.OwnerID), Printable(e.Owner.Kind))
		if e.Command != "" {
			fmt.Fprintf(w, "    delete: %s\n", e.Command)
		}
	}
}

// RenderNotManaged names the services whose backups RunOS does not delete, one on each line.
func RenderNotManaged(w io.Writer, names []string) {
	if len(names) == 0 {
		return
	}
	fmt.Fprintln(w, "RunOS does not manage the backups of these services, and does not delete them:")
	for _, name := range names {
		fmt.Fprintf(w, "  %s\n", Printable(name))
	}
}

// RenderAcceptedBackupDelete writes the two ids of an accepted delete, and how to follow its
// job and read its result.
func RenderAcceptedBackupDelete(w io.Writer, deletionID, jobID, followCommand, readCommand string) {
	fmt.Fprintf(w, "Backup deletion %s is queued as job %s. The files are not deleted yet.\n",
		Printable(deletionID), Printable(jobID))
	fmt.Fprintf(w, "Follow the job: %s\n", followCommand)
	if readCommand != "" {
		fmt.Fprintf(w, "Read the result: %s\n", readCommand)
	}
}
