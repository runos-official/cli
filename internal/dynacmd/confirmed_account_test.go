package dynacmd

import (
	"slices"
	"testing"

	"github.com/runos-official/cli/internal/backupfixture"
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
			run := runBackupCLI(t, prepared.Conductor, signInCommands[s.Kind]...)
			text := run.all()
			if run.err != nil {
				text += run.err.Error()
			}
			s.Check(t, prepared, text, run.err != nil)
		})
	}
}
