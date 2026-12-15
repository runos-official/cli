package cmd

import (
	"os"

	"github.com/runos-official/cli/internal/config"

	"github.com/spf13/cobra"
)

// reasonEnvironmentMismatch is the machine-readable reason of the `error` event, and the name
// the Desktop app and other callers match on, when `runos login` refuses a mixed profile.
const reasonEnvironmentMismatch = "environment_mismatch"

/*
checkLoginEnvironment runs the shared consistency gate (config.CheckEnvironmentConsistency) at one
stage of `runos login`. It is the only place login asks the gate, so every sign-in path that reaches
an issuer or a Conductor auth endpoint (`runos login`, and `runos vpn up` when it must sign in
again) is refused the same way, before the request.

A refusal is reported once through the reporter (a JSON `error` event, with the conflicting URLs and
the fix in its message) and returned, so the process exits non-zero and the terminal user reads the
same text on stderr.
*/
func checkLoginEnvironment(cmd *cobra.Command, cfg *config.Config, stage config.ConsistencyStage, report signInReporter) error {
	if mm := config.CheckEnvironmentConsistency(cfg, stage); mm != nil {
		return failEnvironmentMismatch(cmd, report, mm)
	}
	return nil
}

// failEnvironmentMismatch reports a refusal and returns it as the command's error. The refusal
// already says what to run, so the usage block is left out.
func failEnvironmentMismatch(cmd *cobra.Command, report signInReporter, mm *config.EnvironmentMismatch) error {
	cmd.SilenceUsage = true
	report.Failed(reasonEnvironmentMismatch, mm.Error())
	return mm
}

// environmentOverridden reports whether RUNOS_API_URL or CONSOLE_URL changes an effective URL of
// this profile. Such a process must not rewrite the saved profile from the catalog: the saved URLs
// are not the ones in force, so a catalog entry that matches them says nothing about the sign-in.
// A variable that equals the saved URL changes nothing, so it does not count.
func environmentOverridden(cfg *config.Config) bool {
	api, console := os.Getenv("RUNOS_API_URL"), os.Getenv("CONSOLE_URL")
	return api != "" && api != cfg.ConductorURL || console != "" && console != cfg.ConsoleURL
}

// urlVariableSet reports whether RUNOS_API_URL or CONSOLE_URL is set at all, even to the saved URL.
// The retired-environment move rewrites the saved URLs and clears the sign-in, so a variable that
// equals the retired URL today would conflict with the profile it writes, after the sign-in is
// gone. A process with a variable set pins the profile and never moves it.
func urlVariableSet() bool {
	return os.Getenv("RUNOS_API_URL") != "" || os.Getenv("CONSOLE_URL") != ""
}
