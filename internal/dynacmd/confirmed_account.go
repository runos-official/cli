package dynacmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/runos-official/cli/internal/auth"
	"github.com/runos-official/cli/internal/config"
	"github.com/runos-official/cli/internal/jobs"
	"github.com/runos-official/cli/internal/manifest"
	"github.com/runos-official/cli/internal/output"
	"github.com/spf13/cobra"
)

// One confirmation covers one person, one account and one API address (finding 504, FCR 3312). A delete with backup
// files runs for a long time, and another shell can change the saved sign-in during the run.
// Every later request of the confirmation is checked against the saved sign-in that it is
// about to use. A moved sign-in stops the run: nothing is redirected, and nothing is signed in
// again, because a refresh of the old sign-in could overwrite the change of the other shell.

// AccountMovedError says that the saved account or API address is no longer the one of the
// confirmed request, so the request that met it was not sent.
type AccountMovedError struct {
	// account and api are those of the confirmed request.
	account, api string
	// nowAccount and nowAPI are those of the saved sign-in. Both addresses are the full saved
	// values, which can hold a credential: print them through shownAddress only.
	nowAccount, nowAPI string
	// otherPerson says that the saved sign-in is not the one of the person who confirmed.
	otherPerson bool
}

// Error gives the sentence of the change in the form of a Go error.
func (e *AccountMovedError) Error() string {
	text := e.sentence()
	return strings.ToLower(text[:1]) + strings.TrimSuffix(text[1:], ".")
}

func (e *AccountMovedError) sentence() string {
	if e.otherPerson && e.nowAccount == e.account && e.nowAPI == e.api {
		return fmt.Sprintf("The saved sign-in is no longer the one of the person who confirmed this command. The confirmation was for account %s.", output.Printable(e.account))
	}
	now := output.Printable(e.nowAccount)
	if now == "" {
		now = "not set"
	}
	if e.nowAccount == e.account {
		text := fmt.Sprintf("The saved API address changed to %s while this command ran. The confirmation was for account %s at %s.",
			shownAddress(e.nowAPI), output.Printable(e.account), shownAddress(e.api))
		if shownAddress(e.nowAPI) == shownAddress(e.api) {
			text += " The two addresses differ in a part that is not shown, such as a credential."
		}
		return text
	}
	text := fmt.Sprintf("The saved account changed to %s while this command ran. The confirmation was for account %s.",
		now, output.Printable(e.account))
	if e.nowAPI != e.api {
		text += fmt.Sprintf(" The saved API address changed too. The confirmed request went to %s.", shownAddress(e.api))
	}
	return text
}

// wayBack is what a person does before a command can reach the confirmed account again.
func (e *AccountMovedError) wayBack() string {
	account := "switch to account " + output.Printable(e.account)
	if e.otherPerson {
		account = "sign in again as the person who confirmed, with account " + output.Printable(e.account)
	}
	if e.nowAPI == e.api {
		return account
	}
	return account + " at API address " + shownAddress(e.api)
}

func movedSignIn(err error) *AccountMovedError {
	var moved *AccountMovedError
	errors.As(err, &moved)
	return moved
}

// SentTo is the destination of a request of cmdDef that is sent with cfg to apiURL.
func SentTo(cmdDef manifest.Command, cfg *config.Config, apiURL string) Destination {
	d := destinationOf(cmdDef, cfg, "")
	d.apiURL = apiURL
	return d
}

// StillSaved returns an AccountMovedError when cfg, the saved sign-in that a request is about
// to use, no longer holds the person, the account and the API address of d. The zero Destination, of a
// call that no confirmation covers, binds nothing.
func (d Destination) StillSaved(cfg *config.Config) error {
	if d.accountID == "" {
		return nil
	}
	// The user name and password of an address are never sent, so they make no other target.
	account, apiURL, confirmedURL := cfg.GetAccountID(), cfg.GetAPIURLQuiet(), config.WithoutUserInfo(d.apiURL)
	otherPerson := d.signer != "" && signedInAs(cfg) != d.signer
	// A key and a browser sign-in are kept per account, so a switch back to the account restores them.
	if account != d.accountID && !strings.HasPrefix(d.signer, string(auth.CredentialRoid)+":") {
		otherPerson = false
	}
	if account == d.accountID && apiURL == confirmedURL && !otherPerson {
		return nil
	}
	return &AccountMovedError{account: d.accountID, api: confirmedURL, nowAccount: account, nowAPI: apiURL, otherPerson: otherPerson}
}

// confirmSend refuses a call that moved while its question was open, then records where a
// destructive call goes. The record binds every later request of the confirmation. With --yes
// the invocation is the confirmation.
func (e *Executor) confirmSend(c *cobra.Command, cmdDef manifest.Command, cfg *config.Config, clusterID string) error {
	if err := refuseMovedDestination(c, cmdDef, cfg, clusterID); err != nil {
		return err
	}
	if IsDestructiveCommand(cmdDef) {
		sent := destinationOf(cmdDef, cfg, clusterID)
		sent.apiURL = e.baseURL
		rememberConfirmed(c, &sent)
	}
	return nil
}

// confirmedReporter is the reporter of an invocation whose request Execute sent: its later
// requests stay with the sign-in of that request.
func (e *Executor) confirmedReporter(c *cobra.Command, out io.Writer) BackupReporter {
	r := e.BackupReporter(e.manifest, out)
	if sent := confirmedOf(c); sent != nil {
		r.Confirmed = *sent
	}
	return r
}

// movedNow reports whether the saved sign-in left the confirmation. It sends nothing. A config
// that cannot be read answers nil: the next request reads it too, and fails there.
func (r BackupReporter) movedNow() *AccountMovedError {
	if r.Confirmed == (Destination{}) {
		return nil
	}
	cfg, err := config.Load()
	if err != nil {
		return nil
	}
	return movedSignIn(r.Confirmed.StillSaved(cfg))
}

// follow follows a job. A follow of a confirmation starts only with the confirmed sign-in.
// When the follow fails and the saved sign-in moved meanwhile, the error says so too, because
// the move explains a job that cannot be read. That error names no address of a request.
func (r BackupReporter) follow(ctx context.Context, jobID string) (*jobs.JobStatus, error) {
	job, err := jobs.FollowJobToWriterIf(ctx, jobID, r.Out, r.Confirmed.StillSaved)
	if err != nil && movedSignIn(err) == nil {
		if moved := r.movedNow(); moved != nil {
			err = fmt.Errorf("%w. %w", withoutRequestAddress(err), moved)
		}
	}
	return job, err
}

// stopOwners reports the owners whose delete was not sent because the sign-in moved, and
// fails. incomplete counts the earlier deletes that did not complete. offered says that the
// owner list above holds delete commands.
func (r BackupReporter) stopOwners(moved *AccountMovedError, unsent []output.BackupOwner, total, incomplete int, offered bool, owner string) error {
	fmt.Fprintf(r.Out, "\n%s No further delete of backup files was sent.\n", moved.sentence())
	r.printUnsent(unsent)
	fmt.Fprintf(r.Out, "To delete them, %s and delete them by owner.\n", moved.wayBack())
	if offered {
		fmt.Fprintln(r.Out, "Do not run a delete command that is printed above before that: it runs with the sign-in that is saved then.")
	}
	return fmt.Errorf("the %s is deleted, but %d of %d backup deletes were not sent%s; the files of those owners stay: %w",
		owner, len(unsent), total, sentIncomplete(incomplete), moved)
}

func (r BackupReporter) printUnsent(unsent []output.BackupOwner) {
	fmt.Fprintln(r.Out, "The files of these owners stay:")
	for _, entry := range unsent {
		fmt.Fprintf(r.Out, "  %s %s in integration %s\n",
			output.Printable(entry.OwnerKind), output.Printable(entry.OwnerID), output.Printable(entry.IntegrationID))
	}
}

// sentIncomplete is the part of an error that counts the sent deletes that did not complete.
func sentIncomplete(count int) string {
	switch {
	case count == 1:
		return ", and 1 sent delete did not complete"
	case count > 1:
		return fmt.Sprintf(", and %d sent deletes did not complete", count)
	}
	return ""
}

// printUnfollowed prints an accepted delete whose job the moved sign-in kept this command from
// following. The delete itself went to the confirmed account.
func (r BackupReporter) printUnfollowed(moved *AccountMovedError, accepted acceptedDelete, integrationID string) {
	fmt.Fprintf(r.Out, "%s The delete of backup files was sent to account %s before the change, and this command did not follow its job to the end.\nBefore you run a command below, %s.\n",
		moved.sentence(), output.Printable(moved.account), moved.wayBack())
	r.printAccepted(accepted, integrationID)
}

// printStopped prints what remains of an answered job whose follow ended because the sign-in
// moved.
func (r BackupReporter) printStopped(moved *AccountMovedError, inputs map[string]any, respBody []byte) {
	if accepted, ok := parseAcceptedDelete(respBody); ok {
		integrationID, _ := inputs["integrationId"].(string)
		r.printUnfollowed(moved, accepted, strings.TrimSpace(integrationID))
		return
	}
	jobID := output.Printable(jobIDOf(respBody))
	fmt.Fprintf(r.Out, "%s This command did not follow delete job %s to its end. No delete of backup files was sent. The backup files that job %s was to delete stay.\nTo delete them, %s and follow the job: %s\nThat follow prints the delete command for each backup owner.\n",
		moved.sentence(), jobID, jobID, moved.wayBack(), r.Surface.FollowText(jobID))
}

// unreadNote says why a deletion, or the rest of its results, was not read after the sign-in
// moved. command reads it.
func unreadNote(moved *AccountMovedError, firstPage bool, command string) string {
	what, target := "The rest of the results were not read.", "the next page"
	if firstPage {
		what, target = "the deletion was not read.", "it"
	}
	return fmt.Sprintf("%s %s\nTo read %s, %s, then run: %s", what, moved.sentence(), target, moved.wayBack(), command)
}
