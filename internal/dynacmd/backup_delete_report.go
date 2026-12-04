package dynacmd

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/runos-official/cli/internal/jobs"
	"github.com/runos-official/cli/internal/output"
)

// backupResultLimit is the number of file results at which one report stops reading pages.
// The output names the limit and the command that reads the rest.
const backupResultLimit = 1000

// Deletion reports the deletion of a delete job in its final state. It acts only when the job
// result holds the locator backupDelete, and reports false for every other job. The error is
// non-nil when the delete is not complete.
func (r BackupReporter) Deletion(job *jobs.JobStatus) (bool, error) {
	locator, ok := backupLocator(job)
	if !ok {
		return false, nil
	}
	_, err := r.reportDeletion(job, locator)
	return true, err
}

func backupLocator(job *jobs.JobStatus) (output.BackupDeletion, bool) {
	var result struct {
		BackupDelete output.BackupDeletion `json:"backupDelete"`
	}
	if json.Unmarshal(job.RawResult, &result) != nil {
		return output.BackupDeletion{}, false
	}
	locator := result.BackupDelete
	return locator, locator.DeletionID != "" && locator.IntegrationID != ""
}

// reportDeletion prints every file of one deletion and judges it. No file is read from the
// job result: general job reads are open to viewers, and the deletion read is not. moved is
// set when a read was not sent because the sign-in moved; it does not change the verdict.
func (r BackupReporter) reportDeletion(job *jobs.JobStatus, locator output.BackupDeletion) (moved *AccountMovedError, err error) {
	fmt.Fprintln(r.Out)
	verdict := locator
	read, results, note, moved := r.readDeletion(locator)
	if read != nil {
		// The read settles an interrupted deletion, so its verdict is the later one.
		verdict = *read
		output.RenderBackupDeletion(r.Out, verdict)
		output.RenderBackupResults(r.Out, results)
	} else {
		output.RenderBackupLocator(r.Out, locator)
		note = "The files are not shown: " + note
	}
	if note != "" {
		fmt.Fprintln(r.Out, note)
	}
	// The server decides the verdict. The CLI classifies no outcome.
	if job.Status == "completed" && verdict.Complete == true {
		return moved, nil
	}
	ended := ""
	if job.Status != "completed" {
		ended = "; job ended " + job.Status
	}
	return moved, fmt.Errorf("backup deletion %s is not complete: %s%s; the files that remain stay listed and can be deleted again",
		output.Printable(verdict.DeletionID), countText(verdict), ended)
}

func countText(d output.BackupDeletion) string {
	var parts []string
	for _, count := range []struct {
		label string
		value *int
	}{{"deleted", d.Deleted}, {"refused", d.Refused}, {"failed", d.Failed}, {"skipped", d.Skipped}} {
		if count.value != nil {
			parts = append(parts, fmt.Sprintf("%s %d", count.label, *count.value))
		}
	}
	if len(parts) == 0 {
		return "the server gave no counts"
	}
	return strings.Join(parts, ", ")
}

// readDeletion reads the deletion through its manifest command, page by page. It returns the
// first page, the results of every page read, and a note for the reader. A nil first page
// means that nothing could be read, and the note says why. moved is set when a page was not
// read because the sign-in moved.
func (r BackupReporter) readDeletion(locator output.BackupDeletion) (*output.BackupDeletion, []output.BackupResult, string, *AccountMovedError) {
	cmdDef, ok := r.deletionReadCommand()
	if !ok {
		return nil, nil, "this command list has no command that reads a deletion. Run `runos manifest update`.", nil
	}
	inputs := map[string]any{"integrationId": locator.IntegrationID, "deletionId": locator.DeletionID}
	var first *output.BackupDeletion
	var results []output.BackupResult
	cursor := ""
	for pages := 1; ; pages++ {
		var page output.BackupDeletion
		body, err := r.Surface.Send(cmdDef, inputs, r.Confirmed)
		if err == nil {
			err = json.Unmarshal(body, &page)
		}
		if err == nil && page.DeletionID == "" {
			err = fmt.Errorf("the answer is not a deletion")
		}
		if moved := movedSignIn(err); moved != nil {
			return first, results, unreadNote(moved, first == nil, r.Surface.CommandText(cmdDef, inputs)), moved
		}
		if err != nil {
			if first == nil {
				return nil, nil, "the deletion read failed: " + refusalText(err), nil
			}
			return first, results, fmt.Sprintf("The rest of the results could not be read: %s\nRead the next page: %s",
				refusalText(err), r.Surface.CommandText(cmdDef, inputs)), nil
		}
		if first == nil {
			first = &page
		}
		results = append(results, page.Results...)
		if page.NextCursor == "" {
			return first, results, "", nil
		}
		// A cursor that does not move, or pages without results, must not loop for ever.
		stuck := page.NextCursor == cursor || pages >= backupResultLimit
		cursor = page.NextCursor
		inputs["cursor"] = cursor
		if stuck || len(results) >= backupResultLimit {
			return first, results, fmt.Sprintf("%s not shown: this report stops at %d results. Read the next page: %s",
				missingText(*first, len(results)), backupResultLimit, r.Surface.CommandText(cmdDef, inputs)), nil
		}
	}
}

// missingText names how many selected files the report did not print.
func missingText(d output.BackupDeletion, printed int) string {
	if d.Deleted != nil && d.Refused != nil && d.Failed != nil {
		if missing := *d.Deleted + *d.Refused + *d.Failed - printed; missing > 0 {
			return fmt.Sprintf("%d results are", missing)
		}
	}
	return "More results are"
}
