package cmd

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/runos-official/cli/internal/api"
	"github.com/runos-official/cli/internal/auth"
	"github.com/runos-official/cli/internal/config"
	"github.com/runos-official/cli/internal/roidauth"

	"github.com/spf13/cobra"
)

// roidTextSignIn is the terminal reporter for a roid sign-in. roid's
// approval page asks the person to type the code from the terminal, so
// the code line says that instead of "verify this matches".
type roidTextSignIn struct{ textSignIn }

func (t roidTextSignIn) DeviceCode(userCode, _ string) {
	fmt.Fprintf(t.out, "Opening browser to sign in...\n")
	fmt.Fprintf(t.out, "Code: %s - type this code in the browser to approve this sign-in\n", userCode)
}

/*
pickRoidAccount chooses the account the CLI addresses after a roid sign-in.

The previous account wins while the person is still a member of it, so signing in again never
moves a working setup to another account. Otherwise the first account in a stable order. A person
in no account yet gets none; the sign-in still stands.
*/
func pickRoidAccount(previous string, accounts []string) string {
	sorted := append([]string(nil), accounts...)
	sort.Strings(sorted)
	for _, a := range sorted {
		if a == previous {
			return a
		}
	}
	if len(sorted) == 0 {
		return ""
	}
	return sorted[0]
}

/*
signInOptions are the few things a caller can ask of a sign-in.

requireSamePerson is for the sign-in check a VPN session needs (`runos vpn up`): the check is for
the person who is signed in, so an approval by anybody else is refused and nothing changes.
`runos login` leaves it off, because signing in as someone else is a legitimate reason to run it.

account is for `runos account switch`: the account the sign-in must open. An approval by a person who
is not a member of it is refused and nothing changes.

accountChanged replaces the notice about the VPN, for a caller that reports it itself.
*/
type signInOptions struct {
	requireSamePerson bool
	account           string
	accountChanged    func(previousAccountID, accountID string)
}

/*
roidLoginReporting signs in through roid, the RunOS identity service.

The device flow runs against roid itself; nothing passes through conductor. Every token is bound
to a fresh proof key, and the key and the refresh token go to the credential store. The config
records the issuer, person and proof-key generation.

A previous roid sign-in on this machine is NOT touched until the new one is approved, stored and
saved. It used to be revoked first, so a check that was cancelled, expired or killed before approval
left the person signed out of the CLI, the Console and the Desktop app (FCR 1562). Now it is
retired afterwards, so exactly one is live when this returns and a sign-in that never finished
changes nothing.
*/
func roidLoginReporting(cmd *cobra.Command, cfg *config.Config, report signInReporter, chatty, autoOpenBrowser bool, opts signInOptions) error {
	ctx := cmd.Context()
	if ctx == nil {
		ctx = context.Background()
	}
	previousAccountID := cfg.AccountID
	held := holdPreviousRoidSignIn(ctx, cmd, cfg)
	fresh := cfg.Clone()
	fresh.Roid = nil
	session, err := auth.RoidSession(&fresh)
	if err != nil {
		report.Failed("credential_store", err.Error())
		return err
	}
	session.OnPending = report.Pending
	var account string
	id, err := session.LoginAndPublish(ctx, func(d roidauth.DeviceStart) error {
		// The approval page is the Console of the issuer's environment. A link on another origin
		// means the profile mixes environments, so no code is shown and no browser opens.
		if mm := config.CheckApprovalOrigin(cfg.AuthIssuer, cfg.GetConsoleURL(), d.VerificationURI, d.VerificationURIComplete); mm != nil {
			return mm
		}
		link := d.VerificationURIComplete
		if link == "" {
			link = d.VerificationURI
		}
		report.DeviceCode(d.UserCode, link)
		if autoOpenBrowser {
			time.Sleep(browserOpenDelay)
			report.BrowserOpened(openBrowser(link) == nil, link)
		} else {
			report.BrowserOpened(false, link)
		}
		return nil
	}, func(id roidauth.Identity, previousGeneration, generation string, writeCredentials func() error) error {
		if err := checkRoidApprover(held, id.PersonID, opts.requireSamePerson); err != nil {
			return err
		}
		if opts.account != "" && !slices.Contains(id.Accounts, opts.account) {
			return &notAMemberError{account: opts.account, accounts: id.Accounts}
		}
		account = pickRoidAccount(cmp.Or(opts.account, previousAccountID), id.Accounts)
		record := config.RoidSignIn{
			Issuer: cfg.AuthIssuer, PersonID: id.PersonID, Generation: generation,
			SignedInAt: time.Now().UTC().Format(time.RFC3339),
		}
		if err := cfg.PublishRoidLogin(record, previousGeneration, account, writeCredentials); err != nil {
			return fmt.Errorf("could not save the sign-in: %w", err)
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, errDifferentApprover) {
			report.Failed("different_person", err.Error())
			return err
		}
		var notAMember *notAMemberError
		if errors.As(err, &notAMember) {
			report.Failed("not_a_member", notAMember.Error())
			return notAMember
		}
		var mismatch *config.EnvironmentMismatch
		if errors.As(err, &mismatch) {
			return failEnvironmentMismatch(cmd, report, mismatch)
		}
		// The API server refuses a CLI that is too old. The person reads that sentence alone.
		var tooOld *api.UpdateRequiredError
		if errors.As(err, &tooOld) {
			report.Failed("update_required", tooOld.Error())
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
	report.Authorized()
	held.retire(ctx, cmd.ErrOrStderr())
	if opts.accountChanged != nil {
		opts.accountChanged(previousAccountID, cfg.AccountID)
	} else {
		reportVPNAccountChange(cmd, previousAccountID, cfg.AccountID)
	}
	if chatty {
		fmt.Fprintf(os.Stdout, "\nSigned in as %s.\n", id.PersonID)
		switch {
		case account == "":
			fmt.Println("You are not a member of any account yet.")
		case len(id.Accounts) > 1:
			fmt.Printf("Using account %s (%d accounts in total).\n", account, len(id.Accounts))
		default:
			fmt.Printf("Using account %s.\n", account)
		}
		warmManifestCache(cfg)
	}
	return nil
}

type finishRetirement func(ctx context.Context, complete func(remove func() error) error) error

func captureRecordedRoidSignIn(ctx context.Context, cfg *config.Config) (finishRetirement, error) {
	session, err := recordedRoidSession(cfg)
	if err != nil {
		return nil, &roidauth.LogoutError{Local: err}
	}
	if session == nil {
		return nil, nil
	}
	var verifyRecord func() error
	if cfg.Roid.Generation == "" {
		verifyRecord = func() error {
			saved, err := config.LoadLocal()
			if err != nil {
				return err
			}
			if !cfg.MatchesRoidSignIn(saved) {
				return errors.New("the recorded sign-in changed before cleanup")
			}
			return nil
		}
	}
	retirement, err := session.CaptureRetirement(ctx, cfg.Roid.Generation, verifyRecord)
	if err != nil {
		return nil, &roidauth.LogoutError{Local: err}
	}
	return retirement.Finish, nil
}

// heldSignIn identifies the original sign-in while a replacement is being approved.
type heldSignIn struct {
	person string
	finish finishRetirement
}

// holdPreviousRoidSignIn captures the original generation before the browser approval starts.
func holdPreviousRoidSignIn(ctx context.Context, cmd *cobra.Command, cfg *config.Config) *heldSignIn {
	if cfg.Roid == nil || cfg.Roid.PersonID == "" {
		return nil
	}
	finish, err := captureRecordedRoidSignIn(ctx, cfg)
	if err != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "Warning: could not read the previous sign-in: %v\n", err)
	}
	return &heldSignIn{person: cfg.Roid.PersonID, finish: finish}
}

// retire ends the captured sign-in after the replacement is saved.
func (h *heldSignIn) retire(ctx context.Context, warn io.Writer) {
	if h == nil || h.finish == nil {
		return
	}
	if err := h.finish(ctx, nil); err != nil {
		fmt.Fprintf(warn, "Warning: %v\n", err)
	}
}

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

// checkRoidApprover enforces the VPN reauthentication check before credential publication.
func checkRoidApprover(h *heldSignIn, newPerson string, require bool) error {
	if require && h != nil && h.person != "" && h.person != newPerson {
		return errDifferentApprover
	}
	return nil
}

// endRoidSignIn lets callers discard the sign-in record after local cleanup.
func endRoidSignIn(cmd *cobra.Command, cfg *config.Config) error {
	return reportRoidSignOut(cmd, revokeRecordedRoidSignIn(cfg))
}

// revokeRecordedRoidSignIn uses the issuer that issued the saved credentials.
func revokeRecordedRoidSignIn(cfg *config.Config) error {
	s, err := recordedRoidSession(cfg)
	if err != nil {
		return &roidauth.LogoutError{Local: err}
	}
	if s == nil {
		return nil
	}
	return s.Logout()
}

func recordedRoidSession(cfg *config.Config) (*roidauth.Session, error) {
	if cfg == nil || cfg.Roid == nil || cfg.Roid.PersonID == "" || cfg.Roid.Issuer == "" {
		return nil, nil
	}
	recorded := cfg.Clone()
	recorded.AuthIssuer = cfg.Roid.Issuer
	return auth.RoidSession(&recorded)
}

func reportRoidSignOut(cmd *cobra.Command, err error) error {
	if err == nil {
		return nil
	}
	var result *roidauth.LogoutError
	if errors.As(err, &result) && result.Local == nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "Warning: %v\n", err)
		return nil
	}
	return fmt.Errorf("sign-out is incomplete. Run 'runos logout' to retry: %w", err)
}

// leftoverRoidNote says what a person is left with after `runos config env` moved them to an
// environment that does not use the issuer their roid sign-in was made with: signed out here, the
// sign-in recorded and its secrets in the credential store, until they sign out or in again.
func leftoverRoidNote(cfg *config.Config) string {
	if cfg == nil || cfg.Roid == nil || cfg.Roid.PersonID == "" || cfg.HasRoidSignIn() {
		return ""
	}
	return fmt.Sprintf("Note: this machine still holds a sign-in through the identity service at %s, which this environment does not use, so you are signed out here. Switching back restores it. Run 'runos logout' to end it, or 'runos login' to sign in to this environment (that ends it too).\n", cfg.Roid.Issuer)
}
