package dynacmd

import (
	"regexp"

	"github.com/runos-official/cli/internal/manifest"
)

// inputIsTrue matches how Conductor tells a caller to set a boolean input: `acceptOutage=true`.
var inputIsTrue = regexp.MustCompile(`\b([A-Za-z][A-Za-z0-9_]*)=true\b`)

// flagNamedError is a refusal with the message a person at a terminal can act on. It unwraps to the
// *APIError, so a caller that branches on the status or the body still can.
type flagNamedError struct {
	err     error
	message string
}

func (e *flagNamedError) Error() string { return e.message }
func (e *flagNamedError) Unwrap() error { return e.err }

/*
nameFlags replaces `<input>=true` in a refusal with the flag a person types (FCR 3677). Conductor
writes the message once for the API, MCP and the CLI, so it can only use the name of the input. Only
a boolean input of the command that ran is replaced: any other word may be about something else.
*/
func nameFlags(err error, cmdDef manifest.Command) error {
	apiErr, ok := err.(*APIError)
	if !ok || cmdDef.Input == nil {
		return err
	}
	flags := map[string]string{}
	for _, f := range cmdDef.Input.Flags {
		flags[f.Name] = "--" + flagNameFor(f.Name)
	}
	for _, f := range cmdDef.Input.Fields {
		if f.Type == "boolean" {
			flags[f.Name] = "--" + flagNameFor(f.Name)
		}
	}
	before := apiErr.Error()
	message := inputIsTrue.ReplaceAllStringFunc(before, func(match string) string {
		if flag, ok := flags[inputIsTrue.FindStringSubmatch(match)[1]]; ok {
			return flag
		}
		return match
	})
	if message == before {
		return err
	}
	return &flagNamedError{err: err, message: message}
}
