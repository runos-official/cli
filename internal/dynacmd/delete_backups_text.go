package dynacmd

import (
	"strings"

	"github.com/runos-official/cli/internal/manifest"
	"github.com/spf13/cobra"
)

// What this client does with the input deleteBackups depends on one fact of the manifest:
// whether the command answers a job. This file holds that rule and what the command line says
// about it. No command name takes part.
//
// The manifest text describes the API request, and Conductor owns it. The sentences here
// follow that text and say what the command line adds to the request. They hold no backquote,
// because a flag help reads a backquoted word as the name of the flag value.
const (
	helpDeletesItself = "The text above describes the API request. With --delete-backups, this command deletes the backup files itself, after the owner delete. The delete is permanent: nobody can restore the files."

	helpNeedsFollow = `The text above describes the API request. With --delete-backups, this command deletes the backup files only when you also pass --follow. Without --follow it deletes no backup file: run "runos follow <job-id>" afterwards, and it prints the delete command of each backup owner. A delete is permanent: nobody can restore the files. ` + heldForApprovalSentence

	filesDeletedSentence = "RunOS also deletes the backup files. Nobody can restore them."

	noFollowSentence = `This call deletes no backup file, because it has no --follow. Add --follow to delete them with this call, or run "runos follow <job-id>" afterwards: it prints the delete command of each backup owner.`

	// A delete that waits for an approval answers no job id of its own, so no second step runs.
	heldForApprovalSentence = "If the delete needs an approval, this call deletes no backup file, even with --follow: delete the files by owner after the service is gone."
)

// DeclaresDeleteBackups reports whether cmdDef declares the input deleteBackups.
func DeclaresDeleteBackups(cmdDef manifest.Command) bool {
	return declaresInput(cmdDef, deleteBackupsInput)
}

// AnswersJob reports whether the output of cmdDef declares jobId. Such a command gets
// --follow. Of the commands that declare deleteBackups, it marks those whose backup files can
// be deleted only after the job of the owner delete ended.
func AnswersJob(cmdDef manifest.Command) bool {
	if cmdDef.Output == nil {
		return false
	}
	for _, field := range cmdDef.Output.Fields {
		if field.Name == "jobId" {
			return true
		}
	}
	return false
}

// AfterManifestText puts a sentence of this client after a manifest text, on the same line,
// and ends the manifest text first when it has no full stop.
func AfterManifestText(text, sentence string) string {
	text = strings.TrimSpace(text)
	switch {
	case text == "":
		return sentence
	case !strings.ContainsAny(text[len(text)-1:], ".!?"):
		text += "."
	}
	return text + " " + sentence
}

// deleteBackupsHelp is what the command line says about the option of cmdDef. Empty for a
// command that does not declare it.
func deleteBackupsHelp(cmdDef manifest.Command) string {
	switch {
	case !DeclaresDeleteBackups(cmdDef):
		return ""
	case AnswersJob(cmdDef):
		return helpNeedsFollow
	}
	return helpDeletesItself
}

// longHelp is the Long help of a command: its manifest description, then what this client
// does with deleteBackups.
func longHelp(cmdDef manifest.Command) string {
	text, sentence := buildLongDescription(cmdDef), deleteBackupsHelp(cmdDef)
	switch {
	case sentence == "":
		return text
	case text == "":
		return sentence
	}
	return strings.TrimRight(text, "\n") + "\n\n" + sentence
}

// addDeleteBackupsFlagHelp puts the same sentence after the help of the --delete-backups
// flag. Call it after the flags of cmdDef are registered.
func addDeleteBackupsFlagHelp(cmd *cobra.Command, cmdDef manifest.Command) {
	sentence := deleteBackupsHelp(cmdDef)
	if flag := cmd.Flags().Lookup(flagNameFor(deleteBackupsInput)); flag != nil && sentence != "" {
		flag.Usage = AfterManifestText(flag.Usage, sentence)
	}
}

// followRequested reports whether the invocation carries --follow, the flag that the executor
// reads before it follows a job and runs the second step.
func followRequested(c *cobra.Command) bool {
	if c == nil {
		return false
	}
	follow, _ := c.Flags().GetBool("follow")
	return follow
}
