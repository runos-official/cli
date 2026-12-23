package cmd

import (
	"errors"
	"fmt"
	"io"
	"net/url"

	"github.com/runos-official/cli/internal/auth"
	"github.com/runos-official/cli/internal/manifest"
)

// explainMissingCommandList says why a command or flag was not found on a
// machine that has no command list at all: nearly every command comes from
// that list, so the fault is the fetch and not what the user typed (FCR
// 3283, 2751). startupFault is why the list was not loaded when this run
// began, or nil. It fetches the list once more, because such a failure is
// often short.
func explainMissingCommandList(w io.Writer, loader *manifest.Loader, startupFault error, subject string) {
	_, err := loader.ForceUpdate()
	switch {
	case err == nil:
		cause := ""
		if startupFault != nil {
			cause = fmt.Sprintf(" (%v)", commandListFault(startupFault))
		}
		fmt.Fprintf(w,
			"\nRunOS had no command list when this command started%s, so it did not know this %s.\n"+
				"RunOS has loaded the list now. Run your command again.\n", cause, subject)
	case errors.Is(err, auth.ErrNotAuthenticated), errors.Is(err, manifest.ErrNotAuthenticated):
		fmt.Fprintf(w,
			"\nRunOS could not load its command list, because you are not signed in or your session has expired.\n"+
				"The list names most commands, so this %s may be correct. Run `runos login`, then try again.\n", subject)
	default:
		fmt.Fprintf(w,
			"\nRunOS could not load its command list: %v.\n"+
				"The list names most commands, so this %s may be correct. Run `runos manifest update` once the cause\n"+
				"is solved, then try again.\n", commandListFault(err), subject)
	}
}

// commandListFault is the part of err that names the cause: the API's
// answer, or the network error without the request URL around it.
func commandListFault(err error) error {
	var refused *manifest.StatusError
	if errors.As(err, &refused) {
		return refused
	}
	var request *url.Error
	if errors.As(err, &request) {
		return request.Err
	}
	return err
}
