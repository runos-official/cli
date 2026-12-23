package mcp

import (
	"fmt"
	"slices"
	"strings"

	"github.com/runos-official/cli/internal/dynacmd"
	"github.com/runos-official/cli/internal/manifest"
)

// What the MCP server does with the input deleteBackups, said after the manifest text, which
// describes the API request and belongs to Conductor.
const mcpDeletesBackupsText = "The text above describes the API request. With deleteBackups=true and confirm=true this tool sends the second step itself: it deletes the backup files of each backup owner, permanently. Do not send a backup delete again that the tool sent: the result names each one."

// mcpDeletesBackupsAfterJobText is added for a delete that answers a job. The minutes are
// those of backupWaitLimit, which is read here before any test can shorten it.
var mcpDeletesBackupsAfterJobText = fmt.Sprintf("The tool waits for the delete job, for at most %d minutes. If the wait ends before the job ends, the tool deletes no backup file, and the result says how to delete them. If the delete needs an approval, this call deletes no backup file: send the delete by owner yourself after the service is gone.", int(backupWaitLimit.Minutes()))

// describeDeleteBackups adds that text to the tool of a command that declares deleteBackups,
// and to the description of the property. In the tool description it stands directly under the
// manifest text, before any notice of this server, so that "the text above" names the manifest
// text alone. Call it after the description and the properties of tool are set.
func describeDeleteBackups(tool *Tool, cmdDef manifest.Command) {
	if !dynacmd.DeclaresDeleteBackups(cmdDef) {
		return
	}
	text := mcpDeletesBackupsText
	if dynacmd.AnswersJob(cmdDef) {
		text += " " + mcpDeletesBackupsAfterJobText
	}
	notices := strings.TrimPrefix(tool.Description, cmdDef.Description)
	paragraphs := []string{strings.TrimSpace(cmdDef.Description), text, strings.TrimSpace(notices)}
	tool.Description = strings.Join(slices.DeleteFunc(paragraphs, func(p string) bool { return p == "" }), "\n\n")
	if property, ok := tool.InputSchema.Properties["deleteBackups"]; ok {
		property.Description = dynacmd.AfterManifestText(property.Description, text)
		tool.InputSchema.Properties["deleteBackups"] = property
	}
}
