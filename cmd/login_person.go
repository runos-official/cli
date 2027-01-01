package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"

	"github.com/runos-official/cli/internal/config"
	"github.com/runos-official/cli/internal/roidauth"

	"github.com/spf13/cobra"
)

// signInWay is how the person approved a sign-in. The empty value is a way that no caller named,
// and gets the strict rule.
type signInWay string

const (
	wayCode  signInWay = "code"
	wayLocal signInWay = "local"
)

// personDecision is what happens to a sign-in, judged by the person who approved it.
type personDecision int

const (
	personRefused personDecision = iota
	personAccepted
	personAsked
)

// personCase is what the rule about another person decides from.
type personCase struct {
	// recorded is the person of the sign-in that is recorded for the current issuer, empty for none.
	recorded, approver string
	// samePersonOnly is the rule of `runos vpn up`, whose sign-in is a check of the recorded person.
	samePersonOnly bool
	// canAnswer says that a person reads the command and can answer a question.
	canAnswer bool
	way       signInWay
	// over reads whether the recorded sign-in is over. It asks the network, so the rule calls it
	// only when the answer decides.
	over func() bool
}

/*
decidePerson is the rule about another person.

A person who can answer is asked. A program is refused, with one exception on the code way: when the
recorded sign-in is over. RunOS Desktop shows no Sign Out then, so its user could not go on.
*/
func decidePerson(c personCase) personDecision {
	switch {
	case c.recorded == "" || c.recorded == c.approver:
		return personAccepted
	case c.samePersonOnly:
		return personRefused
	case c.canAnswer:
		return personAsked
	case c.way == wayCode && c.over():
		return personAccepted
	}
	return personRefused
}

var (
	// errDifferentApprover marks each refusal of a sign-in that another person approved.
	errDifferentApprover = errors.New("another person approved this sign-in")
	// errSignInDeclined is the No of the person to the question about another person.
	errSignInDeclined = errors.New("Sign-in cancelled. Nothing was changed")
)

// differentPersonError is errDifferentApprover with the sentence that names the persons. The
// sentence is one line that stays inside the 300 characters that RunOS Desktop shows, also with a
// failed revocation after it.
type differentPersonError struct{ sentence string }

func (e *differentPersonError) Error() string { return e.sentence }

// Unwrap returns errDifferentApprover.
func (e *differentPersonError) Unwrap() error { return errDifferentApprover }

/*
acceptSignIn returns the check of the person who approved, which runs with no lock held and ends
with its context. cfg is the config as the command read it, and way is how the person approved.

wait returns when no read of the recorded sign-in is left. A stop does not wait for a read, and a
read can still have a renewal on its way, so the caller runs wait before the command ends.
*/
func acceptSignIn(cmd *cobra.Command, cfg *config.Config, opts signInOptions, way signInWay) (accept roidauth.Accept, wait func()) {
	reads := &sync.WaitGroup{}
	var before config.RoidSignIn
	if cfg.HasRoidSignIn() {
		before = *cfg.Roid
	}
	accept = func(ctx context.Context, id roidauth.Identity) error {
		if opts.account != "" && !slices.Contains(id.Accounts, opts.account) {
			return &notAMemberError{account: opts.account, accounts: id.Accounts}
		}
		decision := decidePerson(personCase{
			recorded: before.PersonID, approver: id.PersonID,
			samePersonOnly: opts.requireSamePerson,
			canAnswer:      canAnswerSignIn(cmd),
			way:            way,
			over:           func() bool { return signInIsOver(ctx, cfg, reads) },
		})
		// A stop ends the check, whatever it had decided.
		if err := ctx.Err(); err != nil {
			return err
		}
		if decision == personAccepted {
			return nil
		}
		recorded := personLabel(before.Name, before.Email, before.PersonID)
		approver := personLabel(id.Name, id.Email, id.PersonID)
		switch {
		case decision == personAsked:
			return askToReplace(ctx, cmd.ErrOrStderr(), recorded, approver)
		case opts.requireSamePerson:
			return &differentPersonError{fmt.Sprintf("%s approved. Approve as %s, or run 'runos logout' and 'runos login'. Nothing was changed", approver, recorded)}
		}
		return &differentPersonError{fmt.Sprintf("%s approved, but %s is signed in here. Nothing was changed. Run 'runos logout' first", approver, recorded)}
	}
	return accept, reads.Wait
}

// The reporter does not say who reads: account add --json reports in text.
func canAnswerSignIn(cmd *cobra.Command) bool {
	asJSON, _ := cmd.Flags().GetBool("json")
	return !asJSON && stdinIsTerminal() && stdinInForeground()
}

// askToReplace asks the person at the terminal whether approver replaces the sign-in of recorded.
// Every answer but y or yes is a No. The error of ctx means that the command was stopped.
func askToReplace(ctx context.Context, w io.Writer, recorded, approver string) error {
	keyboard := terminalLines()
	keyboard.discard()
	fmt.Fprintf(w, "\nThis CLI is signed in as %s.\n%s approved this sign-in.\nReplace the sign-in of %s? [y/N] ", recorded, approver, recorded)
	answer, err := keyboard.next(ctx)
	if err != nil {
		// Nothing ended the line of the question.
		fmt.Fprintln(w)
		if errors.Is(err, io.EOF) {
			return errSignInDeclined
		}
		return err
	}
	switch strings.ToLower(strings.TrimSpace(answer)) {
	case "y", "yes":
		return nil
	}
	return errSignInDeclined
}
