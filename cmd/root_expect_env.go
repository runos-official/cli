package cmd

import (
	"errors"
	"fmt"
	"os"

	"github.com/runos-official/cli/internal/config"
	"github.com/runos-official/cli/internal/output"
	"github.com/spf13/cobra"
)

// expectedEnvRefusal is set at start-up when RUNOS_EXPECT_ENV names another environment than the one
// in force. The load of the command list can call the API, so it is known before that.
var expectedEnvRefusal error

// allowedInUnexpectedEnv reports whether a command line runs in spite of the refusal: help and
// version, a read of the configuration, and the choice of an environment or an address where there is
// no config file yet.
//
// A change of an existing file is refused. The shell reached a configuration that it does not
// expect, probably the one of the person, and `config env` would move that to another environment.
//
// `mcp cursor-guard` runs too: it reads no configuration, and a guard that does not answer protects
// nothing.
func allowedInUnexpectedEnv(args []string, refusal error) bool {
	if len(args) == 0 {
		return false
	}
	switch args[0] {
	case "help", "version":
		return true
	case "-h", "--help", "-v", "--version":
		return len(args) == 1
	case "mcp":
		return len(args) == 2 && args[1] == "cursor-guard"
	case "config":
		var env *config.UnexpectedEnv
		if errors.As(refusal, &env) && env.NoConfig && choosesEnvironment(args[1:]) {
			return true
		}
		return len(args) == 1 || args[1] == "get" || args[1] == "env" && len(args) == 2 ||
			len(args) == 2 && (args[1] == "-h" || args[1] == "--help")
	}
	return false
}

// choosesEnvironment reports whether the arguments of `runos config` say which environment or address
// to use. Another first setting would write a config for the default environment.
func choosesEnvironment(args []string) bool {
	if len(args) < 2 {
		return false
	}
	if args[0] == "env" {
		return true
	}
	return args[0] == "set" && (args[1] == "api-url" || args[1] == "console-url" || args[1] == "auth-issuer")
}

// exitWithoutExplaining ends an allowed command that failed. The helpers that explain a failure can
// call the API and write the command list, and this shell must do neither.
func exitWithoutExplaining(executed *cobra.Command, err error) {
	if shouldPrintSuppressedError(rootCmd.SilenceErrors, executed, rootCmd) {
		fmt.Fprintln(output.PlainStderr{}, "Error:", err.Error())
	}
	var ec interface{ ExitCode() int }
	if errors.As(err, &ec) {
		os.Exit(ec.ExitCode())
	}
	os.Exit(1)
}
