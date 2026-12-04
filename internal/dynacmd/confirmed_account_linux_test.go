package dynacmd

import (
	"slices"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/backupfixture"
	"github.com/spf13/cobra"
)

// An answered question binds the second step as --yes does: the saved account changes after
// the confirmed owner delete is sent.
func TestAnsweredOwnerDeleteKeepsItsSignIn(t *testing.T) {
	for _, s := range backupfixture.SignInScenarios() {
		// A scenario that switches back needs a writer for the report, which --json sends to stderr.
		if s.Kind != backupfixture.ClusterDeleteKind || s.SwitchBack {
			continue
		}
		t.Run(s.Name, func(t *testing.T) {
			prepared := s.Prepare(t)
			root := &cobra.Command{Use: "runos", SilenceErrors: true, SilenceUsage: true}
			root.AddCommand(NewBuilder(backupfixture.Manifest(), NewExecutor(prepared.Conductor.URL)).BuildCommands()...)
			// The report of --json goes to stderr, which the terminal helper captures.
			args := slices.DeleteFunc(slices.Clone(signInCommands[s.Kind]), func(a string) bool { return a == "--yes" })
			root.SetArgs(append(args, "--json"))

			stderr, err := answerYesAtTerminal(t, root, func() {})

			text := strings.ReplaceAll(stderr, "\r\n", "\n")
			if err != nil {
				text += err.Error()
			}
			s.Check(t, prepared, text, err != nil)
		})
	}
}
