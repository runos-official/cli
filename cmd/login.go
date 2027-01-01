package cmd

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/runos-official/cli/internal/auth"
	"github.com/runos-official/cli/internal/config"
	"github.com/runos-official/cli/internal/manifest"

	"github.com/spf13/cobra"
)

// accountIDCharset bounds a user-supplied account id before it is
// persisted and later joined into request paths (/:aid/...). Restricting
// to alphanumerics keeps a typo'd or hostile value from injecting path
// separators; the 1-64 bound is a generous superset of real ids.
var accountIDCharset = regexp.MustCompile(`^[a-zA-Z0-9]{1,64}$`)

var loginCmd = &cobra.Command{
	Use:   "login",
	Short: "Authenticate with RunOS",
	Long: `Opens a browser to authenticate with RunOS using your existing account.

Approve the sign-in with one click when the browser opens on this computer.
While you wait for approval, type c and press Enter to get a code instead.
If the terminal shows a code, open the address, type the code and approve.
Use --no-browser to get a code for a browser on another computer.

When another person approves than the one who is signed in here, the CLI asks
before it replaces the sign-in. With --json, or without a terminal, it refuses:
run 'runos logout' first.

For headless / CI use, pass --api-key to store a credential (a personal
access token or an account API key) instead of the browser flow. Put the
credential in RUNOS_API_KEY, from your secret store, and pass --api-key
with no value:

  runos login --api-key --account-id <id>

A credential written after --api-key still works, but shell history and
the process list can record it, so the CLI prints a warning.

--account-id is required with --api-key: it selects the account your
requests target, with no fallback to any account already in config. A
Personal Access Token follows your own role in that account; an Account
API Key can independently hold grants in several accounts at once, and
this flag only picks which one the CLI addresses by default. To address
another account with the same credential for one command, set
RUNOS_ACCOUNT_ID.

The stored credential is used for all subsequent commands and cleared by
'runos logout'. The RUNOS_API_KEY environment variable still takes
precedence over a stored key.`,
	RunE: runLogin,
}

func init() {
	loginCmd.Flags().BoolP("json", "j", false, "Report the browser sign-in as a stream of JSON events, one per line (browser_sign_in, device_code, browser_opened, pending, authorized, error)")
	registerNoBrowserFlag(loginCmd)
	registerLoginAPIKeyFlag(loginCmd.Flags())
	loginCmd.Flags().String("account-id", "", "Account ID your requests target (required with --api-key; a credential may be authorized in more than one account, this only sets the default)")
	// Signing in to another account takes that account's tunnel down, so this command dials the
	// daemon and has to declare the override like every other command that does.
	registerSocketFlag(loginCmd)
}

// resolveLoginAccountID validates the account id to persist for an
// api-key login. --account-id is mandatory: it selects the account every
// subsequent request targets by default (the :aid path segment), so
// falling back to a stale config value would silently point the new
// credential's requests at the wrong tenant. This is true whether the
// credential's own AUTHORITY is scoped to one account (a Personal
// Access Token, which follows the holder's role there) or spans several
// (an Account API Key's independent grants, finding 1107/1109: the
// credential is not necessarily scoped to only this account, only the
// CLI's default request target is). An empty flag is therefore a hard
// error, never a fallback. The CI env path (RUNOS_API_KEY +
// RUNOS_ACCOUNT_ID) pairs them explicitly and does not use this.
func resolveLoginAccountID(flagAID string) (string, error) {
	aid := strings.TrimSpace(flagAID)
	if aid == "" {
		return "", fmt.Errorf("--api-key requires --account-id <id> (it selects the account your requests target; find the id in the console)")
	}
	if !accountIDCharset.MatchString(aid) {
		return "", fmt.Errorf("account id %q is not a valid shape (expected alphanumeric, 1-64 chars)", aid)
	}
	return aid, nil
}

func runLogin(cmd *cobra.Command, args []string) error {
	flagKey, _ := cmd.Flags().GetString("api-key")
	apiKey, inArgv, err := resolveLoginAPIKey(flagKey, args, os.Getenv)
	if err != nil {
		return err
	}
	if strings.TrimSpace(apiKey) != "" {
		if inArgv {
			warnSecretInArgv(cmd.ErrOrStderr(), "--api-key",
				"Put the credential in "+auth.APIKeyEnvVar+" and run 'runos login --api-key --account-id <id>' instead.")
		}
		return loginWithAPIKey(cmd, apiKey)
	}
	noBrowser, _ := cmd.Flags().GetBool("no-browser")
	if useJSON, _ := cmd.Flags().GetBool("json"); useJSON {
		// The code and the address become readable by something other than a person: RunOS Desktop
		// shows them in a window, so the person can type the code on the page at the address.
		return interactiveLoginReporting(cmd, &jsonSignIn{out: cmd.OutOrStdout()}, false, !noBrowser)
	}
	return interactiveLoginReporting(cmd, textSignIn{out: cmd.OutOrStdout()}, true, !noBrowser)
}

/*
The same sign-in, reporting through `report`.

`chatty` is separate from the reporter on purpose. The closing "Authenticated successfully!" and
the manifest-cache notice are prose for a terminal; written into a JSON stream they would corrupt
the last line a caller is parsing, and a caller reading events already knows it succeeded because
it was told.
*/
func interactiveLoginReporting(cmd *cobra.Command, report signInReporter, chatty bool, autoOpenBrowser bool) error {
	return interactiveLoginReportingWith(cmd, report, chatty, autoOpenBrowser, signInOptions{})
}

// interactiveLoginReportingWith is interactiveLoginReporting with options.
func interactiveLoginReportingWith(cmd *cobra.Command, report signInReporter, chatty bool, autoOpenBrowser bool, opts signInOptions) error {
	// A sign-in that fails is no mistake in the command line, so the flags are not listed after it.
	cmd.SilenceUsage = true
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("failed to load config: %w", err)
	}
	// The gate runs before any request: first the cases that need only the config, so a mixed
	// profile is refused before the catalog is read or a recorded sign-in is retired, then the
	// full gate once the catalog has had its chance to fill an empty issuer (FCR 3277).
	if err := checkLoginEnvironment(cmd, cfg, config.ConsistencyLocal, report); err != nil {
		return err
	}
	if _, err := moveOffRetiredEnvironment(cmd, cfg, report); err != nil {
		var mm *config.EnvironmentMismatch
		if errors.As(err, &mm) {
			return failEnvironmentMismatch(cmd, report, mm)
		}
		report.Failed("credential_store", err.Error())
		return err
	}
	refreshEmptyAuthIssuer(cfg, report, cmd.ErrOrStderr())
	if err := checkLoginEnvironment(cmd, cfg, config.ConsistencyFull, report); err != nil {
		return err
	}
	found, err := checkSignInService(cfg, report)
	if err != nil {
		return err
	}
	return roidLoginReporting(cmd, cfg, found, report, chatty, autoOpenBrowser, opts)
}

/*
How long to leave the device code on screen before opening a browser.

Long enough to read a short code and register that a window appeared; short enough that nobody
wonders whether the command is stuck. The browser stealing focus the same instant the window opens
is what this exists to prevent.
*/
var browserOpenDelay = 2 * time.Second

// loginWithAPIKey persists a credential (a personal access token or an
// account API key; the CLI does not infer which) to
// ~/.runos/config.json (0600) and switches the active credential to it,
// clearing any other sign-in so exactly one credential is
// live and 'runos logout' has a single thing to clear. The token is
// never echoed back.
func loginWithAPIKey(cmd *cobra.Command, apiKey string) error {
	cmd.SilenceUsage = true

	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("failed to load config: %w", err)
	}

	flagAID, _ := cmd.Flags().GetString("account-id")
	aid, err := resolveLoginAccountID(flagAID)
	if err != nil {
		return err
	}

	previousAccountID := cfg.AccountID
	if err := endRoidSignIn(cmd, cfg); err != nil {
		return err
	}
	cfg.ApplyAPIKeyLogin(aid, strings.TrimSpace(apiKey), time.Now().UTC().Format(time.RFC3339))
	if err := cfg.Save(); err != nil {
		return fmt.Errorf("failed to save credentials: %w", err)
	}
	reportVPNAccountChange(cmd, previousAccountID, aid)

	fmt.Printf("Stored API key for account %s.\n", aid)
	fmt.Println("The CLI will use this credential for authentication. Run 'runos logout' to clear it.")
	fmt.Printf("Note: the %s environment variable, when set, still takes precedence over the stored key.\n", auth.APIKeyEnvVar)
	warmManifestCache(cfg)
	return nil
}

// forgetCommandListChecks lets the next command ask for the command list again after a new sign-in
// (FCR 1390).
func forgetCommandListChecks(cfg *config.Config) {
	if configDir, err := config.Dir(); err == nil {
		manifest.NewLoader(cfg.GetAPIURLQuiet(), configDir).ForgetChecks()
	}
}

// warmManifestCache best-effort fetches the CLI manifest right after a
// successful login so the dynamic commands (apps show, services list, ...)
// are available on the very next invocation, with no manual 'runos
// manifest update' step. Silent on failure: the next command's first-run
// bootstrap retries the fetch.
func warmManifestCache(cfg *config.Config) {
	configDir, err := config.Dir()
	if err != nil {
		return
	}
	loader := manifest.NewLoader(cfg.GetAPIURL(), configDir)
	if _, err := loader.LoadAfterSignIn(); err != nil {
		return
	}
	fmt.Println("Run 'runos --help' to see available commands.")
}

/*
Take a tunnel down when a sign-in lands on a different account.

FPL26 D3: the tunnel never outlives the identity that opened it. Every other path that changes
identity does this, and `runos login` did not, so a tunnel opened on one account carried on routing
that account's traffic after the person signed in to another. The daemon kept the old session
token, the old device key and the old routes, and nothing anywhere said so.

It is the same function `runos vpn up` calls for its confirmation, and THAT caller already tore
down on an account change. The teardown had been added to one caller instead of to the step every
caller shares.

Quiet on the ordinary paths. `disconnectVPNForAccountChange` no-ops when the account did not
change and when there was no previous account, and a machine with no VPN service at all is the
common case, not a failure.
*/
func reportVPNAccountChange(cmd *cobra.Command, previousAccountID, accountID string) {
	socketPath, _ := cmd.Flags().GetString("socket")
	result := disconnectVPNForAccountChange(socketPath, previousAccountID, accountID)
	if result.Message != "" {
		fmt.Fprintln(cmd.ErrOrStderr(), result.Message)
	}
}
