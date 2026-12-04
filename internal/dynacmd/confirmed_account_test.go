package dynacmd

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/backupfixture"
	"github.com/runos-official/cli/internal/config"
	"github.com/runos-official/cli/internal/jobs"
	"github.com/spf13/cobra"
)

// One confirmation covers one account and one API address (finding 504, ruling K5 of the
// objective plan). The table of backupfixture covers every request of one confirmation.

// signInCommands are the typed commands of the three confirmed calls.
var signInCommands = map[backupfixture.DeleteKind][]string{
	backupfixture.ClusterDeleteKind: clusterDelete,
	backupfixture.ServiceDeleteKind: append(slices.Clone(serviceDelete), "--follow"),
	backupfixture.BackupDeleteKind: {"integrations", "backup-files", "delete", "intg1",
		"--owner-kind", "cluster", "--owner-id", "abc123", "--yes", "--follow"},
}

func TestOneConfirmationCoversOneSignIn(t *testing.T) {
	for _, s := range backupfixture.SignInScenarios() {
		t.Run(s.Name, func(t *testing.T) {
			prepared := s.Prepare(t)
			var report bytes.Buffer
			run := runBackupReport(t, prepared, s, &report, signInCommands[s.Kind]...)
			text := run.all() + report.String()
			if run.err != nil {
				text += run.err.Error()
			}
			s.Check(t, prepared, text, run.err != nil)
		})
	}
}

// runBackupReport is runBackupCLI for a scenario. The report of a scenario that switches back
// goes through a writer that acts as the second shell.
func runBackupReport(t *testing.T, prepared backupfixture.SignInRun, s backupfixture.Scenario, report io.Writer, args ...string) cliRun {
	t.Helper()
	if !s.SwitchBack {
		return runBackupCLI(t, prepared.Conductor, args...)
	}
	root := &cobra.Command{Use: "runos", SilenceErrors: true, SilenceUsage: true}
	root.AddCommand(NewBuilder(backupfixture.Manifest(), NewExecutor(prepared.Conductor.URL)).BuildCommands()...)
	root.SetOut(prepared.Report(s, report))
	root.SetArgs(args)
	return cliRun{err: root.Execute()}
}

// The follow of an owner delete job can end with the job in its final state and still report
// that the sign-in moved. No delete by owner follows, also when the saved sign-in is the
// confirmed one again.
func TestMoveSeenByTheFollowOfTheOwnerDeleteStaysSeen(t *testing.T) {
	c := backupfixture.New(t)
	c.SetupSwitchableHome(t)
	confirmed := Destination{accountID: backupfixture.AccountID, apiURL: c.URL}
	seen := confirmed.StillSaved(&config.Config{AccountID: backupfixture.OtherAccountID, ConductorURL: c.URL})
	job := &jobs.JobStatus{ID: backupfixture.ServiceJobID, Status: "completed",
		RawResult: []byte(backupfixture.BackupOwnersResult(t, false, nil, backupfixture.ServiceOwner()))}
	var report bytes.Buffer
	reporter := NewExecutor(c.URL).BackupReporter(backupfixture.Manifest(), &report)
	reporter.Confirmed = confirmed

	err := reporter.finishFollow(context.Background(), job, fmt.Errorf("work items unavailable. %w", seen),
		map[string]any{"deleteBackups": true}, []byte(`{"jobId":"`+backupfixture.ServiceJobID+`"}`))

	if err == nil || !strings.Contains(err.Error(), "1 of 1 backup deletes were not sent") {
		t.Errorf("error = %v", err)
	}
	if got := c.Lines(); len(got) != 0 {
		t.Errorf("requests = %v, want none", got)
	}
	assertHolds(t, report.String(), "The saved account changed to acct2", "  service postgresql-ab123 in integration intg1")
}

// A credential can stand in several parts of an API address. A report names the address
// without them.
func TestMovedSignInNamesNoCredentialOfAnAddress(t *testing.T) {
	t.Setenv("RUNOS_ACCOUNT_ID", "")
	t.Setenv("RUNOS_API_URL", "")
	addresses := []string{
		"https://zz-user:zz-secret@api.example.com",
		"https://zz-secret@api.example.com/base",
		"https://api.example.com?token=zz-secret",
		"https://api.example.com#zz-secret",
		"https://api.example.com/zz-secret",
		"zz-user:zz-secret@api.example.com",
		"https://zz-user:12/zz-secret@api.example.com",
		"https://zz-user:zz-secret@api.example.com/%zz",
	}
	for _, address := range addresses {
		for _, moved := range []error{
			Destination{accountID: "acct1", apiURL: address}.StillSaved(&config.Config{AccountID: "acct1", ConductorURL: "https://other.example.com"}),
			Destination{accountID: "acct1", apiURL: "https://other.example.com"}.StillSaved(&config.Config{AccountID: "acct1", ConductorURL: address}),
			Destination{accountID: "acct1", apiURL: address}.StillSaved(&config.Config{AccountID: "acct2", ConductorURL: "https://other.example.com"}),
		} {
			change := movedSignIn(moved)
			if change == nil {
				t.Fatalf("%s: no change", address)
			}
			for _, text := range []string{change.Error(), change.sentence(), change.wayBack()} {
				if strings.Contains(text, "zz-") {
					t.Errorf("%s: the text holds a part of the credential: %s", address, text)
				}
			}
			if !strings.Contains(change.sentence(), "acct1") {
				t.Errorf("%s: the sentence lacks the confirmed account: %s", address, change.sentence())
			}
		}
	}
}
