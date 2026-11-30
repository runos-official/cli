package cmd

import (
	"fmt"
	"strings"

	"github.com/runos-official/cli/internal/apps"
)

// secretValuesNotComparedSentence is the one sentence every names-only
// drift output carries, in apps diff and in the deploy drift gate.
const secretValuesNotComparedSentence = "Secret values were not compared: this credential may not read secret values."

// printSecretEnvNamesSection renders a secretEnv section that was
// compared by key names only, or not at all. It is always printed, and
// never folds into the "In sync:" line, so no output reads as a claim
// that secret values match.
func printSecretEnvNamesSection(s apps.SectionDiff) {
	fmt.Println()
	fmt.Println(sectionRule("secretEnv", statusLabel(s.Status)))
	fmt.Printf("  %s\n", secretValuesNotComparedSentence)
	if s.Status == apps.StatusNamesUnavailable {
		fmt.Println("  This server does not give secret key names to this credential, so secret keys were not compared either.")
		return
	}
	if len(s.ServerOnlyKeys) > 0 {
		fmt.Printf("  On the server, not in the local file: %s\n", strings.Join(s.ServerOnlyKeys, ", "))
	}
	if len(s.LocalOnlyKeys) > 0 {
		fmt.Printf("  In the local file, not on the server: %s\n", strings.Join(s.LocalOnlyKeys, ", "))
	}
	if s.Status == apps.StatusKeysMatch {
		fmt.Println("  The secret key names match.")
	}
}
