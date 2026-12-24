package cmd

import (
	"fmt"
	"os"

	"github.com/runos-official/cli/internal/auth"
	"github.com/runos-official/cli/internal/config"
)

/*
printConfigOverrides says on stderr which variables of this shell win over the saved config, for one
key or, when key is empty, for all of them (FCR 1624). Without it `config get` and `whoami` name two
accounts and nothing says why. Stdout stays as it was, because scripts read it.

The value of the credential variable is never printed, and an address is printed without its user
information.
*/
func printConfigOverrides(cfg *config.Config, key string) {
	note := func(name, format string, args ...any) {
		if key == "" || key == name {
			fmt.Fprintf(os.Stderr, "Note: "+format+"\n", args...)
		}
	}
	for _, o := range []struct{ key, variable, saved string }{
		{"account-id", "RUNOS_ACCOUNT_ID", cfg.AccountID},
		{"cid", "RUNOS_CLUSTER_ID", cfg.DefaultClusterID},
	} {
		if value := os.Getenv(o.variable); value != "" && value != o.saved {
			note(o.key, "%s is set, so commands use the %s %s, not the saved one.", o.variable, o.key, value)
		}
	}
	for _, o := range []struct{ key, variable, saved string }{
		{"console-url", "CONSOLE_URL", cfg.ConsoleURL},
		{"api-url", "RUNOS_API_URL", cfg.ConductorURL},
	} {
		if value := os.Getenv(o.variable); value != "" && value != o.saved {
			note(o.key, "the %s comes from %s, not from the saved config.", o.key, o.variable)
		}
	}
	if auth.UsingAPIKey() {
		note("", "%s is set, so commands use that credential, not the saved sign-in.", auth.APIKeyEnvVar)
	}
}
