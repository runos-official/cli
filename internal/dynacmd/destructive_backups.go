package dynacmd

import (
	"fmt"

	"github.com/runos-official/cli/internal/manifest"
)

// deleteBackupsInput is the boolean input of an owner delete that also deletes the backup
// files of the owner. The manifest has no marker for it; the input name is the contract.
const deleteBackupsInput = "deleteBackups"

// backupSentence says what this call does to the backup files, from the collected input and
// from --follow. Empty for a command that does not declare the input. An absent value and
// false keep the files. Every other value reads as a delete: the alarming reading is the safe
// one. A delete that answers a job deletes the files only when the call follows that job.
func backupSentence(cmdDef manifest.Command, input map[string]any, follow bool) string {
	if !DeclaresDeleteBackups(cmdDef) {
		return ""
	}
	if v, present := input[deleteBackupsInput]; !present || v == false {
		return fmt.Sprintf("The backup files stay. Pass --%s to delete them too.", flagNameFor(deleteBackupsInput))
	}
	switch {
	case !AnswersJob(cmdDef):
		return filesDeletedSentence
	case follow:
		return filesDeletedSentence + " " + heldForApprovalSentence
	}
	return noFollowSentence + " " + heldForApprovalSentence
}

// declaresInput reports whether cmdDef declares name as a field, a flag or an extra field.
func declaresInput(cmdDef manifest.Command, name string) bool {
	for _, in := range declaredInputs(cmdDef) {
		if in.name == name {
			return true
		}
	}
	return false
}
