package mcp

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/runos-official/cli/internal/manifest"
)

// revealArgName is the tool argument through which an MCP caller asks for a
// secret value. It is a tool-schema argument, not a manifest field, so it
// never reaches the wire.
const revealArgName = "reveal"

// contentTools are the sensitive_read tools whose answer is content the
// caller asked for and not a credential. Every other tool of that tier needs
// reveal=true, so a new one is hidden until somebody adds it here.
var contentTools = map[string]bool{
	"ask":                       true,
	"services_valkey_data":      true,
	"services_minio_get-object": true,
}

// needsReveal reports whether the answer of a manifest command is a secret
// that MCP hides until the caller asks for it (FCR 1574).
func needsReveal(cmdDef manifest.Command) bool {
	return contains(cmdDef.MCP, "sensitive_read") && !contentTools[manifestToolName(cmdDef.Command)]
}

// refuseUnrevealedSecret refuses a tool call that would return a secret and
// did not state reveal=true.
//
// What a tool returns stays in the model's context and in its transcript, so
// the value goes there only when somebody asked for it. The refusal comes
// before any request: nothing is read that is not shown, and each read that
// the server records for these commands is a reveal. The server still decides
// whether this credential may read the secret.
func refuseUnrevealedSecret(cmdDef manifest.Command, args map[string]any) error {
	if !needsReveal(cmdDef) {
		return nil
	}
	if reveal, _ := args[revealArgName].(bool); reveal {
		return nil
	}
	returns := ""
	if names := cmdDef.Output.FieldNames(); len(names) > 0 {
		returns = " It returns: " + strings.Join(names, ", ") + "."
	}
	return fmt.Errorf("%s returns a secret value, which is hidden by default. Nothing was read.%s Re-send this call with reveal=true only when the user needs the value itself: it then stays in this conversation", cmdDef.Command, returns)
}

// createDatabaseTool makes a database and answers the password of its owner:
// a new one, or the one in use when RunOS already manages that user.
const createDatabaseTool = "services_mysql_create-database"

const hiddenPasswordNote = "hidden: RunOS did not confirm that this password is new, so it may already be in use. The database was created. To read the password, call services_mysql_user-credentials with reveal=true, and only when the user needs the value itself"

// hideReusedPassword takes the password out of a create-database answer when
// the user already had it, unless the call states reveal=true (FCR 1574). A
// password that the call just made is shown, because this is the moment to
// hand it over. The call is not refused: the write is done, and only the
// answer says which password it is. A server that does not say so, and an
// answer that cannot be read, count as a password in use.
func hideReusedPassword(cmdDef manifest.Command, args map[string]any, body []byte) []byte {
	if manifestToolName(cmdDef.Command) != createDatabaseTool {
		return body
	}
	if reveal, _ := args[revealArgName].(bool); reveal {
		return body
	}
	answer := map[string]json.RawMessage{}
	if err := json.Unmarshal(body, &answer); err != nil || answer == nil {
		answer = map[string]json.RawMessage{}
	}
	if string(answer["passwordReused"]) == "false" {
		return body
	}
	if string(answer["passwordReused"]) != "true" {
		// A server older than this field may put the password in these URLs too.
		delete(answer, "connections")
	}
	note, _ := json.Marshal(hiddenPasswordNote)
	answer["password"] = note
	hidden, err := json.Marshal(answer)
	if err != nil {
		return note
	}
	return hidden
}

// describeReveal adds the reveal argument to a tool that needs it, and says
// so in the description, which is what the model reads when it picks a call.
func describeReveal(tool *Tool, cmdDef manifest.Command) {
	if tool.Name == createDatabaseTool {
		tool.InputSchema.Properties[revealArgName] = Property{
			Type:        "boolean",
			Description: "Set true to return the password also when the user already had it. Without it the database is created and only a new password is shown.",
			Default:     false,
		}
		tool.Description = strings.TrimSpace(tool.Description + "\n\nSECRET: a new password is shown once. A password that was already in use is hidden. Pass reveal=true only when the user needs the value itself.")
		return
	}
	if !needsReveal(cmdDef) {
		return
	}
	tool.InputSchema.Properties[revealArgName] = Property{
		Type:        "boolean",
		Description: "Set true to return the secret value into this conversation. Without it the call is refused and nothing is read.",
		Default:     false,
	}
	tool.Description = strings.TrimSpace(tool.Description + "\n\nSECRET: hidden by default. Pass reveal=true only when the user needs the value itself.")
}
