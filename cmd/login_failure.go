package cmd

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/runos-official/cli/internal/api"
	"github.com/runos-official/cli/internal/config"
	"github.com/runos-official/cli/internal/roidauth"

	"github.com/spf13/cobra"
)

// errDifferentApprover is the plain refusal for a sign-in check approved by someone else.
var errDifferentApprover = errors.New("you approved as a different account holder than the one signed in here. Nothing was changed. Open the sign-in link in the browser that is signed in as the right person, then try again")

// notAMemberError is the refusal of a sign-in that cannot open the account it was asked for.
type notAMemberError struct {
	account  string
	accounts []string
}

func (e *notAMemberError) Error() string {
	of := "no account"
	if len(e.accounts) > 0 {
		of = strings.Join(slices.Sorted(slices.Values(e.accounts)), ", ")
	}
	return fmt.Sprintf("the person who approved this sign-in is not a member of account %s, but of %s. Nothing was changed", e.account, of)
}

/*
reportSignInFailure reports why a sign-in failed and returns the error of the command.

The sentence and the error keep the whole of err: a credential that could not be revoked is named
there, after the reason.
*/
func reportSignInFailure(cmd *cobra.Command, report signInReporter, err error) error {
	var notAMember *notAMemberError
	var mismatch *config.EnvironmentMismatch
	var tooOld *api.UpdateRequiredError
	switch {
	case errors.Is(err, errDifferentApprover):
		report.Failed("different_person", err.Error())
		return err
	case errors.As(err, &notAMember):
		report.Failed("not_a_member", err.Error())
		return err
	case errors.Is(err, config.ErrSignInChanged):
		report.Failed("sign_in_changed", err.Error())
		return err
	case errors.Is(err, roidauth.ErrSignInInterrupted):
		report.Failed("cancelled", err.Error())
		return err
	case errors.As(err, &mismatch):
		return failEnvironmentMismatch(cmd, report, mismatch)
	// The API server refuses a CLI that is too old. The person reads that sentence alone, and
	// only that sentence is printed for its error, so a failed revocation gets a line of its own.
	case errors.As(err, &tooOld):
		message := tooOld.Error()
		var unrevoked *roidauth.UnrevokedError
		if errors.As(err, &unrevoked) {
			fmt.Fprintln(cmd.ErrOrStderr(), "Warning: "+unrevoked.Note())
			message += " " + unrevoked.Note()
		}
		report.Failed("update_required", message)
		return tooOld
	}
	var oe *roidauth.Error
	reason := "failed"
	if errors.As(err, &oe) {
		reason = oe.Code
	}
	report.Failed(reason, err.Error())
	return fmt.Errorf("sign-in failed: %w", err)
}
