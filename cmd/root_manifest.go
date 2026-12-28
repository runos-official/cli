package cmd

import (
	"github.com/runos-official/cli/internal/config"
	"github.com/runos-official/cli/internal/dynacmd"
	"github.com/runos-official/cli/internal/manifest"
	"github.com/spf13/cobra"
)

func isAuthenticationCommand(cmd *cobra.Command) bool {
	return cmd == loginCmd || cmd == logoutCmd
}

// Startup must reach authentication and credential recovery before a manifest can use the old sign-in.
// The Cursor guard sends no request and writes no file: Cursor starts it before every MCP call.
func skipsStartupManifest(argv []string) bool {
	if isKubeCredentialRun(argv) {
		return true
	}
	cmd, _, _ := rootCmd.Find(argv[1:])
	return isAuthenticationCommand(cmd) || cmd == mcpCursorGuardCmd
}

// shouldBootstrapManifest reports whether PersistentPreRunE should
// attempt to fetch the manifest on this command invocation. Returns
// true when the local cache is missing AND the command is one that
// might use the manifest (i.e. not version/help/config/update/manifest
// itself). Pure function so the skip-list contract is testable.
//
// V6 fix: pre-fix, no first-run bootstrap existed, so manifest-driven
// commands like `runos services sync` hard-failed on a fresh CI install
// while `runos deploy` (statically defined) only soft-warned. Bootstrap
// here unifies both paths.
func shouldBootstrapManifest(cmdName, parentName string, manifestPresent bool) bool {
	if manifestPresent {
		return false
	}
	switch cmdName {
	case "config", "env", "version", "help", "update":
		return false
	}
	// `runos manifest update` does its own fetch. Skip the bootstrap to
	// avoid double-fetching.
	if parentName == "manifest" {
		return false
	}
	return true
}

func registerDynamicCommands() error {
	// The load below can call the API of the environment that nobody expects.
	if expectedEnvRefusal != nil {
		return expectedEnvRefusal
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	// Get config directory for manifest storage
	configDir, err := config.Dir()
	if err != nil {
		return err
	}

	// Load manifest from Conductor API
	loader := manifest.NewLoader(cfg.GetAPIURL(), configDir)
	m, err := loader.Load()
	if err != nil {
		return err
	}

	// Build and register commands
	// Pass existing commands that have static subcommands so dynamic commands merge with them.
	// Static `config` and `deploy` commands also need to be registered as existing so the
	// dynamic builder merges any manifest-side definitions instead of producing duplicate
	// top-level entries (which used to render `config` and `deploy` twice in `runos --help`).
	executor := dynacmd.NewExecutor(cfg.GetAPIURL())
	builder := dynacmd.NewBuilder(m, executor).
		WithExistingCommands(clustersCmd, servicesCmd, appsCmd, jobsCmd, configCmd, deployCmd, mcpCmd, vmsCmd, vpnCmd, accountCmd, accessCmd, kubeCmd)

	for _, cmd := range filterShadowedCommands(rootCmd, builder.BuildCommands()) {
		rootCmd.AddCommand(cmd)
	}

	return nil
}
