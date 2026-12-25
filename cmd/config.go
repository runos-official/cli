package cmd

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/runos-official/cli/internal/config"

	"github.com/spf13/cobra"
)

var configCmd = &cobra.Command{
	Use:   "config",
	Short: "Manage CLI configuration",
	Long: `View and modify CLI configuration settings.

A script or an agent can set RUNOS_EXPECT_ENV to the environment that it means, for example
beta. When the configuration is for another environment, or there is none, a command then
stops with exit code 1 before any request. When the variable is not set, nothing changes.
'runos config get env' shows the environment in force.`,
}

var configEnvCmd = &cobra.Command{
	Use:   "env [environment]",
	Short: "Set the target environment, or list the environments",
	Long: `Set the target environment for the CLI, or list them when given no argument.

This fetches the environment configuration from the RunOS CDN and applies
the specified environment preset. You will need to login again after switching.

To use custom URLs (e.g. for local development), set all three of them, in any order:
  runos config set api-url http://localhost:3025
  runos config set console-url http://localhost:5177
  runos config set auth-issuer <issuer-url>    # or: runos config set auth-issuer firebase

Setting api-url or console-url away from the environment's preset clears the issuer
that preset named, because that issuer belongs to the other environment. An issuer you set
yourself is kept. 'runos login' refuses a profile whose URLs and issuer name different
environments, before it asks any server to approve a sign-in.

Examples:
  runos config env          # list the environments and their URLs
  runos config env beta`,
	// Zero args LISTS rather than fails (B3). ExactArgs(1) printed a usage
	// block that named no environment, so the one thing the caller was
	// missing was the one thing the error withheld.
	Args: cobra.MaximumNArgs(1),
	RunE: runConfigEnv,
}

var configSetCmd = &cobra.Command{
	Use:   "set <key> <value>",
	Short: "Set a configuration value",
	Long: `Set a configuration value. Available keys:
  cid          Default cluster ID for commands
  console-url  Console URL for browser authentication
  api-url      Conductor API URL
  auth-issuer  Sign-in issuer URL of the environment, or "firebase" for the Firebase sign-in

api-url, console-url and auth-issuer name one environment between them. Setting api-url or
console-url away from the environment's preset clears the issuer that preset named; name
the issuer of the new environment with auth-issuer. 'runos login' refuses a mixed profile.`,
	Args: cobra.ExactArgs(2),
	RunE: runConfigSet,
}

var configGetCmd = &cobra.Command{
	Use:   "get [key]",
	Short: "Get configuration value(s)",
	Long:  `Get a specific configuration value or all values if no key is provided.`,
	Args:  cobra.MaximumNArgs(1),
	RunE:  runConfigGet,
}

var configGetJSON bool

func init() {
	configCmd.AddCommand(configEnvCmd)
	configCmd.AddCommand(configSetCmd)
	configCmd.AddCommand(configGetCmd)

	configGetCmd.Flags().BoolVarP(&configGetJSON, "json", "j", false, "Output as JSON")
}

// formatEnvironmentList renders the CDN's environments with their URLs,
// marking the one in force and the CDN's own default. Pure so the
// rendering is testable without a network call.
func formatEnvironmentList(rc *config.RemoteConfig, currentEnv string) string {
	names := make([]string, 0, len(rc.Environments))
	for name := range rc.Environments {
		names = append(names, name)
	}
	sort.Strings(names)

	var sb strings.Builder
	sb.WriteString("Environments:\n")
	for _, name := range names {
		marks := ""
		if name == currentEnv {
			marks += " (current)"
		}
		if name == rc.Default {
			marks += " (default)"
		}
		sb.WriteString(fmt.Sprintf("  %s%s\n", name, marks))
		sb.WriteString(fmt.Sprintf("    Console: %s\n", rc.Environments[name].Domains.Console))
		sb.WriteString(fmt.Sprintf("    API:     %s\n", rc.Environments[name].Domains.APIURL()))
	}
	sb.WriteString("\nSwitch with: runos config env <environment>\n")
	return sb.String()
}

func runConfigEnv(cmd *cobra.Command, args []string) error {
	cmd.SilenceUsage = true
	if len(args) == 0 {
		rc, err := config.FetchRemoteConfig()
		if err != nil {
			return err
		}
		current := ""
		if cfg, cerr := config.Load(); cerr == nil {
			current = cfg.GetEnv()
		}
		fmt.Fprint(cmd.OutOrStdout(), formatEnvironmentList(rc, current))
		return nil
	}
	envName := args[0]

	fmt.Printf("Fetching configuration for %s...\n", envName)

	cfg, err := config.InitFromRemoteEnv(envName)
	if err != nil {
		return err
	}

	fmt.Printf("Configured %s environment\n", envName)
	fmt.Printf("  Console:   %s\n", cfg.ConsoleURL)
	fmt.Printf("  API:       %s\n", cfg.ConductorURL)
	fmt.Print(leftoverRoidNote(cfg))
	fmt.Printf("\nRun 'runos login' to authenticate.\n")
	return nil
}

// configKeyAliases maps file-form (snake_case, as it appears in
// ~/.runos/config.json) and other historical spellings to the canonical
// CLI key. Users who read the file and then try `config get` /
// `config set` with the file key shouldn't hit "unknown config key";
// I8-I closes that footgun.
var configKeyAliases = map[string]string{
	"default_cluster_id": "cid",
	"account_id":         "account-id",
	"console_url":        "console-url",
	"conductor_url":      "api-url",
	"api_url":            "api-url",
	"auth_issuer":        "auth-issuer",
}

// configSettableKeys is the canonical list of keys `runos config set`
// accepts, in display order.
var configSettableKeys = []string{"cid", "console-url", "api-url", "auth-issuer"}

// configGettableKeys lists every key `runos config get` knows about.
// Includes the two read-only keys (`env`, `account-id`) the setter
// doesn't accept, so the error message for an unknown key shows the
// user the full surface they can read.
var configGettableKeys = []string{"env", "account-id", "cid", "console-url", "api-url", "auth-issuer"}

// normalizeConfigKey applies configKeyAliases and returns the canonical
// CLI key. Unknown keys are returned unchanged so the caller can emit
// the "unknown config key" error with the original spelling for clarity.
func normalizeConfigKey(key string) string {
	if alias, ok := configKeyAliases[key]; ok {
		return alias
	}
	return key
}

// cidCharset bounds the shape of a cluster id stored as the CLI default.
// Mirrors conductor's normalizeCid regex (lowercase alphanumeric, 3-16
// chars); the cluster id charset is server-determined so this stays in
// sync if conductor ever widens or narrows the rule.
var cidCharset = regexp.MustCompile(`^[a-z0-9]{3,16}$`)

// validateConfigSet enforces per-key value constraints for
// `runos config set`. Pre-fix the setter accepted any string for any
// key, including the empty string for cid, which silently broke every
// downstream command that fell back to the default cluster. Validation
// runs before the write so a typo can't poison the config file.
// Regression target: I18-J.
func validateConfigSet(key, value string) error {
	switch key {
	case "cid":
		if value == "" {
			return fmt.Errorf("cid must not be empty; use 'runos clusters list' to find a valid cluster id")
		}
		if !cidCharset.MatchString(value) {
			return fmt.Errorf("cid %q is not a valid cluster id shape (expected lowercase alphanumeric, 3-16 chars); use 'runos clusters list' to find a valid cluster id", value)
		}
	case "console-url", "api-url":
		if value == "" {
			return fmt.Errorf("%s must not be empty", key)
		}
		u, err := url.Parse(value)
		if err != nil || u.Scheme == "" || u.Host == "" {
			return fmt.Errorf("%s must be a valid URL with scheme and host (got %q)", key, config.PrintedAddress(value))
		}
		if u.Scheme != "http" && u.Scheme != "https" {
			return fmt.Errorf("%s scheme must be http or https (got %q)", key, u.Scheme)
		}
		// FCR 1577: plain http only to this machine. A credential or a sign-in to any other host
		// would travel in clear.
		if err := config.ValidateTransportURL(value); err != nil {
			return fmt.Errorf("%s %w", key, err)
		}
	case "auth-issuer":
		return validateAuthIssuer(value)
	}
	return nil
}

// authIssuerFirebase is the auth-issuer value that goes back to the
// Firebase sign-in.
const authIssuerFirebase = config.AuthIssuerFirebase

/*
validateAuthIssuer accepts the value of `config set auth-issuer`: "firebase", or an issuer URL that
config.ValidateIssuer accepts (https, or http on a loopback host; an origin with no path). The CDN
config is held to the same rule in Config.ApplyEnvironmentAuth.
*/
func validateAuthIssuer(value string) error {
	if value == authIssuerFirebase {
		return nil
	}
	if value == "" {
		return fmt.Errorf("auth-issuer must be the issuer URL, or %q to sign in through Firebase", authIssuerFirebase)
	}
	if err := config.ValidateIssuer(value); err != nil {
		return fmt.Errorf("auth-issuer: %w", err)
	}
	return nil
}

// configSetUnknownKeyError builds the diagnostic for a `config set
// <key> <value>` call whose key isn't one of the settable keys.
// Distinguishes read-only keys (env, account-id) from genuinely unknown
// keys so the error redirects the user to the canonical setter instead
// of misleadingly claiming the key doesn't exist. Pure helper so the
// regression test pins each branch by string match.
func configSetUnknownKeyError(rawKey, normalizedKey string) error {
	switch normalizedKey {
	case "env":
		return fmt.Errorf("config key 'env' is read-only via 'config set'; use 'runos config env <environment>' to change the target environment")
	case "account-id":
		return fmt.Errorf("config key 'account-id' is set by the auth flow; run 'runos login' to refresh it")
	}
	return fmt.Errorf("unknown config key: %s\nValid keys: %s", rawKey, strings.Join(configSettableKeys, ", "))
}

// initDefaultConfig writes the default environment's config file. A var so
// tests stub the CDN fetch.
var initDefaultConfig = config.InitFromRemote

func runConfigSet(cmd *cobra.Command, args []string) error {
	cmd.SilenceUsage = true
	key := normalizeConfigKey(args[0])
	value := args[1]

	if !slices.Contains(configSettableKeys, key) {
		return configSetUnknownKeyError(args[0], key)
	}
	if err := validateConfigSet(key, value); err != nil {
		return err
	}
	if !config.Exists() {
		if _, err := initDefaultConfig(); err != nil {
			return fmt.Errorf("no config file exists and the default environment could not be fetched or saved: %w\nCheck network access and that ~/.runos is writable, then retry", err)
		}
	}
	var catalog *config.RemoteConfig
	if key == "console-url" || key == "api-url" {
		catalog = catalogForURLSetter()
	}
	var cfg config.Config
	clearedIssuer, previousURL := "", ""
	if _, err := cfg.UpdateLocal(func(current *config.Config) bool {
		previousIssuer := current.AuthIssuer
		cleared := false
		switch key {
		case "cid":
			current.DefaultClusterID = value
		case "console-url":
			previousURL = current.ConsoleURL
			cleared = current.SetConsoleURL(value, catalog)
		case "api-url":
			previousURL = current.ConductorURL
			cleared = current.SetAPIURL(value, catalog)
		case "auth-issuer":
			current.SetAuthIssuer(value)
		}
		if cleared {
			clearedIssuer = previousIssuer
		}
		return true
	}); err != nil {
		return fmt.Errorf("failed to save config: %w", err)
	}

	shown := value
	if key == "console-url" || key == "api-url" {
		shown = config.PrintedAddress(value)
	}
	fmt.Printf("Set %s = %s\n", key, shown)
	fmt.Print(urlChangeNotice(key, value, previousURL))
	if clearedIssuer != "" {
		fmt.Print(clearedIssuerNotice(clearedIssuer))
	}
	if key == "cid" {
		// The value isn't verified against the server here: validating
		// would require a network roundtrip and reuse of the auth path,
		// which is heavier than the CLI-config surface should carry.
		// Surface the verification step instead so a typo is recoverable
		// (I8-J).
		fmt.Println("Note: cluster id not verified against the server. Run 'runos clusters list' to confirm it exists in your account.")
	}
	return nil
}

// urlChangeNotice says what a new URL replaces, and names the variable that still
// wins over it in this shell. Every session with the same config directory reads
// the saved URL, so the change must show in the output of the one that made it.
func urlChangeNotice(key, value, previous string) string {
	variable := map[string]string{"api-url": "RUNOS_API_URL", "console-url": "CONSOLE_URL"}[key]
	if variable == "" {
		return ""
	}
	notice := ""
	if previous != "" && previous != value {
		notice = fmt.Sprintf("Before: %s\n", config.PrintedAddress(previous))
	}
	if inForce := os.Getenv(variable); inForce != "" && inForce != value {
		notice += fmt.Sprintf("Note: %s is set, so commands in this shell still use %s.\n", variable, config.PrintedAddress(inForce))
	}
	return notice
}

func runConfigGet(cmd *cobra.Command, args []string) error {
	cmd.SilenceUsage = true
	cfg, err := config.Load()
	if err != nil {
		return configErr(cmd, fmt.Errorf("failed to load config: %w", err))
	}

	all := map[string]string{
		// GetEnv, not the stored field: the label is only true while the
		// URLs are the ones that environment wrote (B3).
		"env":         cfg.GetEnv(),
		"account-id":  cfg.AccountID,
		"cid":         cfg.DefaultClusterID,
		"console-url": config.PrintedAddress(cfg.GetConsoleURL()),
		"api-url":     config.PrintedAddress(cfg.GetAPIURL()),
		"auth-issuer": cfg.AuthIssuer,
	}
	key := ""
	if len(args) > 0 {
		key = normalizeConfigKey(args[0])
	}
	printConfigOverrides(cfg, key)

	if len(args) == 0 {
		if configGetJSON {
			return emitConfigJSON(cmd, all)
		}
		fmt.Printf("env:         %s\n", all["env"])
		fmt.Printf("account-id:  %s\n", all["account-id"])
		fmt.Printf("cid:         %s\n", all["cid"])
		fmt.Printf("console-url: %s\n", all["console-url"])
		fmt.Printf("api-url:     %s\n", all["api-url"])
		fmt.Printf("auth-issuer: %s\n", all["auth-issuer"])
		return nil
	}

	value, ok := all[key]
	if !ok {
		return configErr(cmd, fmt.Errorf("unknown config key: %s\nValid keys: %s", args[0], strings.Join(configGettableKeys, ", ")))
	}
	if configGetJSON {
		return emitConfigJSON(cmd, map[string]string{key: value})
	}
	fmt.Println(value)
	return nil
}

// configErr routes runConfigGet errors through the I4-G JSON envelope
// when `--json` is set, so MCP wrappers and CI consumers parsing the
// stdout JSON don't trip on a plain-text "Error: ..." line that the
// other --json-aware commands (apps/clusters/deploy) consistently
// envelope. Without this, `runos config get nonexistent --json` was the
// only --json command in the surface to violate the envelope contract.
func configErr(cmd *cobra.Command, err error) error {
	if configGetJSON {
		return emitJSONError(cmd, err)
	}
	return err
}

func emitConfigJSON(cmd *cobra.Command, payload map[string]string) error {
	enc := json.NewEncoder(cmd.OutOrStdout())
	enc.SetIndent("", "  ")
	return enc.Encode(payload)
}
