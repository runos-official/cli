package cmd

import (
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/runos-official/cli/internal/api"
	"github.com/runos-official/cli/internal/auth"
	"github.com/runos-official/cli/internal/config"
	"github.com/runos-official/cli/internal/manifest"

	"github.com/spf13/cobra"
)

const (
	pollInterval = 2 * time.Second
	pollTimeout  = 5 * time.Minute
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
	loginCmd.Flags().BoolP("json", "j", false, "Report the browser sign-in as a stream of JSON events, one per line (device_code, pending, authorized, error)")
	loginCmd.Flags().Bool("no-browser", false, "Print the sign-in link instead of opening a browser; the caller opens it. Use when a UI shows the device code and opens the link on a click")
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
		// The device id and the URL become readable by something other than a person: RunOS Desktop
		// shows them in a window so the id can be checked against the browser and the URL used when
		// the browser does not open.
		return interactiveLoginReporting(cmd, &jsonSignIn{out: cmd.OutOrStdout()}, false, !noBrowser)
	}
	return interactiveLoginReporting(cmd, textSignIn{out: os.Stdout}, true, !noBrowser)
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

// interactiveLoginReportingWith is interactiveLoginReporting with options. Only the roid sign-in
// reads them.
func interactiveLoginReportingWith(cmd *cobra.Command, report signInReporter, chatty bool, autoOpenBrowser bool, opts signInOptions) error {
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
	useRoid, err := useRoidSignIn(cfg, report, cmd.ErrOrStderr())
	if err != nil {
		return err
	}
	if useRoid {
		if t, ok := report.(textSignIn); ok {
			report = roidTextSignIn{t}
		}
		return roidLoginReporting(cmd, cfg, report, chatty, autoOpenBrowser, opts)
	}
	previousAccountID := cfg.AccountID
	session, err := browserAuthenticateReporting(cfg, report, autoOpenBrowser)
	if err != nil {
		return err
	}
	if err := endRoidSignIn(cmd, cfg); err != nil {
		report.Failed("credential_store", err.Error())
		return err
	}
	memberships, _ := sessionMemberships(cfg, session)
	commitBrowserSession(cfg, session, memberships)
	if err := cfg.Save(); err != nil {
		return fmt.Errorf("failed to save credentials: %w", err)
	}
	reportVPNAccountChange(cmd, previousAccountID, cfg.AccountID)
	if chatty {
		// Naming the account, because `runos login` always opens the window and
		// signing into a DIFFERENT account is a legitimate reason to run it, so
		// which one you ended up on is the thing most worth saying.
		fmt.Printf("\n%s\n", loginOutcomeMessage(previousAccountID, cfg.AccountID))
		warmManifestCache(cfg)
	}
	return nil
}

/*
How long to leave the device code on screen before opening a browser.

Long enough to read a short code and register that a window appeared; short enough that nobody
wonders whether the command is stuck. The browser stealing focus the same instant the window opens
is what this exists to prevent.
*/
const browserOpenDelay = 2 * time.Second

type browserSession struct {
	AccountID    string
	Firebase     *config.FirebaseConfig
	RefreshToken string
	// IDToken is the token the sign-in returned. It reads the login's memberships without spending
	// the refresh token on a second exchange. It is never stored.
	IDToken    string
	SignedInAt string
}

var authenticateInBrowser = browserAuthenticate

/*
commitBrowserSession makes the session active on session.AccountID and stores it for every account
in memberships.

The same refresh token opens every account the login is a member of, so storing it for each one is
what lets `account switch` reach them without a browser. Nil memberships stores it for the active
account only, which is what a sign-in did before memberships existed.
*/
func commitBrowserSession(cfg *config.Config, session browserSession, memberships []api.UserAccount) {
	cfg.ApplySessionLogin(session.AccountID, session.Firebase, session.RefreshToken, session.SignedInAt)
	cfg.ShareSessionWithAccounts(memberAccountIDs(memberships), session.Firebase, session.RefreshToken, session.SignedInAt)
}

// deviceAuthSession is the session a completed device authorization produced. The browser flow and
// `login preauth` both build it here, so the two cannot store different things.
func deviceAuthSession(resp *api.PollDeviceAuthResponse, signIn *auth.SignInResponse) browserSession {
	return browserSession{
		AccountID: resp.AccountID,
		Firebase: &config.FirebaseConfig{
			APIKey:     resp.Firebase.APIKey,
			AuthDomain: resp.Firebase.AuthDomain,
			ProjectID:  resp.Firebase.ProjectID,
		},
		RefreshToken: signIn.RefreshToken,
		IDToken:      signIn.IDToken,
		SignedInAt:   time.Now().UTC().Format(time.RFC3339),
	}
}

// browserAuthenticate completes browser authentication without changing local context.
func browserAuthenticate(cfg *config.Config, progress io.Writer) (browserSession, error) {
	return browserAuthenticateReporting(cfg, textSignIn{out: progress}, true)
}

/*
The device-code flow itself, reporting through `report` rather than writing prose.

One flow, two reporters (see login_events.go). The state transitions live HERE and are not
duplicated for the JSON form: a second code path for authentication is exactly the thing that
drifts and then differs in the one case nobody tested.
*/
func browserAuthenticateReporting(
	cfg *config.Config,
	report signInReporter,
	autoOpenBrowser bool,
) (browserSession, error) {

	// Initiate device auth with Conductor API
	conductorClient := api.NewClient(cfg.GetAPIURL())
	initResp, err := conductorClient.InitiateDeviceAuth()
	if err != nil {
		reportGateRefusal(report, err)
		return browserSession{}, fmt.Errorf("failed to initiate device auth: %w", err)
	}

	deviceID := initResp.DeviceID
	token := initResp.Token

	// Build browser URL with deviceId-token in path
	browserURL := fmt.Sprintf("%s/account/connect-device/%s-%s",
		cfg.GetConsoleURL(),
		deviceID,
		token,
	)

	// The code FIRST, then the browser. Argument evaluation used to open the browser before this
	// call ran, so a UI driving the CLI could not show the code until a browser already had focus,
	// and the comparison the code exists for had nothing to compare against.
	report.DeviceCode(deviceID, browserURL)
	if autoOpenBrowser {
		// A beat, so the code is read before the browser takes the screen. It costs a terminal user
		// nothing (the id is already printed) and it is the difference between a window someone
		// sees and one that is covered the instant it appears.
		time.Sleep(browserOpenDelay)
		report.BrowserOpened(openBrowser(browserURL) == nil, browserURL)
	} else {
		// The CALLER opens it, when the person asks. A UI can then show the code, let them read it,
		// and open the browser on a click; the comparison stops being a race against a window
		// appearing. Reported as "not opened" because that is true, and it is what makes the URL
		// the prominent thing on screen.
		report.BrowserOpened(false, browserURL)
	}

	deadline := time.Now().Add(pollTimeout)

	for time.Now().Before(deadline) {
		resp, err := conductorClient.PollDeviceAuth(deviceID, token)
		if err != nil {
			if !reportGateRefusal(report, err) {
				report.Failed("unreachable", err.Error())
			}
			return browserSession{}, fmt.Errorf("failed to check authorization: %w", err)
		}

		if resp.Success {
			report.Authorized()

			if resp.Firebase == nil {
				return browserSession{}, fmt.Errorf("missing firebase config in response")
			}

			signIn, err := auth.ExchangeCustomToken(resp.CustomToken, resp.Firebase.APIKey)
			if err != nil {
				return browserSession{}, fmt.Errorf("failed to exchange token: %w", err)
			}
			return deviceAuthSession(resp, signIn), nil
		}

		switch resp.Error {
		case "authorization_pending":
			report.Pending()
			time.Sleep(pollInterval)
			continue
		case "expired":
			report.Failed("expired", "authorization expired - please try again")
			return browserSession{}, fmt.Errorf("authorization expired - please try again")
		case "used":
			report.Failed("used", "token already used - please try again")
			return browserSession{}, fmt.Errorf("token already used - please try again")
		case "invalid":
			report.Failed("invalid", resp.Message)
			return browserSession{}, fmt.Errorf("invalid request: %s", resp.Message)
		default:
			report.Failed(resp.Error, resp.Message)
			return browserSession{}, fmt.Errorf("authorization failed (error=%s): %s", resp.Error, resp.Message)
		}
	}

	report.Failed("timeout", "authorization timed out - please try again")
	return browserSession{}, fmt.Errorf("authorization timed out - please try again")
}

// loginWithAPIKey persists a credential (a personal access token or an
// account API key; the CLI does not infer which) to
// ~/.runos/config.json (0600) and switches the active credential to it,
// clearing any Firebase refresh-token state so exactly one credential is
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
