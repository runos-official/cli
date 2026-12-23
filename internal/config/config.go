// Package config manages CLI configuration including environment presets and credentials.
package config

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"time"
)

const (
	configDirName  = ".runos"
	configFileName = "config.json"

	// remoteConfigURL is the URL of the remote RunOS configuration file.
	remoteConfigURL = "https://runoscdn.com/configs/current.json"
)

// FirebaseConfig holds Firebase project credentials for authentication.
type FirebaseConfig struct {
	APIKey     string `json:"api_key,omitempty"`
	AuthDomain string `json:"auth_domain,omitempty"`
	ProjectID  string `json:"project_id,omitempty"`
}

// RemoteDomains holds the domain URLs for a RunOS environment.
//
// The CDN config publishes both `api` (current) and `conductor` (legacy)
// pointing at the same URL during the rename transition. APIURL()
// prefers `api` and falls back to `conductor` so older CDN payloads
// keep working until the legacy field is dropped.
type RemoteDomains struct {
	Console   string `json:"console"`
	API       string `json:"api,omitempty"`
	Conductor string `json:"conductor,omitempty"`
}

// APIURL returns the API URL for this environment, preferring the
// canonical `api` field and falling back to the legacy `conductor`
// field. Always use this rather than reading the struct fields
// directly, so adding more aliases later is a one-line change.
func (d RemoteDomains) APIURL() string {
	if d.API != "" {
		return d.API
	}
	return d.Conductor
}

// RemoteEnvironment represents a single environment entry in the remote config.
type RemoteEnvironment struct {
	Domains RemoteDomains `json:"domains"`
	Auth    RemoteAuth    `json:"auth,omitempty"`
}

// RemoteConfig represents the remote configuration file fetched from the CDN.
type RemoteConfig struct {
	Default      string                       `json:"default"`
	Environments map[string]RemoteEnvironment `json:"environments"`
}

// Config represents the persisted CLI configuration stored in ~/.runos/config.json.
type Config struct {
	Env          string `json:"env,omitempty"`
	ConsoleURL   string `json:"console_url,omitempty"`
	ConductorURL string `json:"conductor_url,omitempty"`
	// EnvAPIURL is the API URL the named environment wrote. GetEnv
	// compares it against ConductorURL, so an api-url set by hand cannot
	// leave the `env` label naming an environment the CLI no longer talks
	// to (B3). Empty on a config written before this field existed.
	EnvAPIURL string `json:"env_api_url,omitempty"`
	// EnvConsoleURL, EnvAuthIssuer and AuthIssuerExplicit are the preset provenance (FCR 3277): what
	// the named environment wrote, and whether the issuer is the person's own choice. See
	// env_provenance.go.
	EnvConsoleURL      string          `json:"env_console_url,omitempty"`
	EnvAuthIssuer      string          `json:"env_auth_issuer,omitempty"`
	AuthIssuerExplicit bool            `json:"auth_issuer_explicit,omitempty"`
	AccountID          string          `json:"account_id,omitempty"`
	DefaultClusterID   string          `json:"default_cluster_id,omitempty"`
	RefreshToken       string          `json:"refresh_token,omitempty"`
	APIKey             string          `json:"api_key,omitempty"` // stored secret credential (a Personal Access Token or an Account API Key); set by `runos login --api-key`, takes precedence over Firebase, overridden by the RUNOS_API_KEY env var
	Firebase           *FirebaseConfig `json:"firebase,omitempty"`
	SignedInAt         string          `json:"signed_in_at,omitempty"` // RFC3339 timestamp of login
	KnownAccounts      []KnownAccount  `json:"known_accounts,omitempty"`
	// AuthIssuer is the roid issuer the environment signs in through.
	// Empty means Firebase. Environment state: logout keeps it.
	AuthIssuer string      `json:"auth_issuer,omitempty"`
	Roid       *RoidSignIn `json:"roid,omitempty"`
}

// ApplySessionLogin records a Firebase refresh-token session on the
// config and clears any stored secret credential (c.APIKey). Both
// non-secret login paths (interactive browser `runos login`, device
// `runos login preauth`) call this so exactly one credential is live
// afterward. The APIKey clear is the load-bearing part: ResolveToken
// ranks a stored secret above the Firebase refresh session, so a
// leftover key from a prior `runos login --api-key` would shadow the
// fresh login and every call would 401 with "Invalid token" despite
// login reporting success. This is the mirror of loginWithAPIKey
// clearing RefreshToken in reverse.
func (c *Config) ApplySessionLogin(accountID string, firebase *FirebaseConfig, refreshToken, signedInAt string) {
	c.forgetDefaultClusterOnAccountChange(accountID)
	c.AccountID = accountID
	c.Firebase = firebase
	c.RefreshToken = refreshToken
	c.SignedInAt = signedInAt
	c.APIKey = ""
	c.Roid = nil
	c.RememberAccount(accountID, signedInAt)
	c.rememberCredential(accountID, refreshToken, "", firebase, signedInAt)
}

/*
ApplyAPIKeyLogin stores a secret credential (a Personal Access Token or an Account API Key) for
one account, clearing the Firebase credential so exactly one is live and `runos logout` has a
single thing to clear.

Separate from ApplySessionLogin because a secret credential is not a session: it carries no
sign-in time and no refresh token. It shares the account-change rule because accountID here is the
CLI's default request target, not necessarily the full extent of the credential's own authority:
a Personal Access Token's authority IS that one account, but an Account API Key can independently
hold grants in several accounts, and switching the default target still means the cluster default
from the PREVIOUS target is stale (finding 1109).
*/
func (c *Config) ApplyAPIKeyLogin(accountID, apiKey, signedInAt string) {
	c.forgetDefaultClusterOnAccountChange(accountID)
	c.APIKey = apiKey
	c.AccountID = accountID
	c.SignedInAt = signedInAt
	c.RefreshToken = ""
	c.Firebase = nil
	c.Roid = nil
	c.RememberAccount(accountID, signedInAt)
	c.rememberCredential(accountID, "", apiKey, nil, signedInAt)
}

/*
ClearSession is what signing out leaves behind, which is the ENVIRONMENT and nothing about a person.

The URLs stay: clearing them would silently move a signed-out machine back to the default
environment, and that is not what signing out means. The default cluster does NOT stay; it is
account state, and after a logout there is no account for it to belong to.
*/
func (c *Config) ClearSession() {
	c.Roid = nil
	c.RefreshToken = ""
	c.Firebase = nil
	c.AccountID = ""
	c.SignedInAt = ""
	c.APIKey = ""
	c.DefaultClusterID = ""
	c.ClearActiveAccount()
	// EVERY account, not just the active one. `logout` means signed out, and
	// leaving a usable credential behind for an account the person switched
	// away from would make `account switch` silently sign them back in.
	for i := range c.KnownAccounts {
		c.KnownAccounts[i].RefreshToken = ""
		c.KnownAccounts[i].APIKey = ""
		c.KnownAccounts[i].Firebase = nil
		c.KnownAccounts[i].SignedInAt = ""
	}
}

/*
Clone returns a copy that shares no mutable state with c, for a caller that changes the config and
may have to put it back.

A plain struct copy is NOT enough. It shares the KnownAccounts backing array, and activating an
account rewrites that array in place (the active flags, the last-used time, the sort order). So
restoring from a plain copy restored the credential fields and left the account list changed.
*/
func (c *Config) Clone() Config {
	clone := *c
	clone.Firebase = copyFirebase(c.Firebase)
	if c.Roid != nil {
		roid := *c.Roid
		clone.Roid = &roid
	}
	if c.KnownAccounts == nil {
		return clone
	}
	clone.KnownAccounts = make([]KnownAccount, len(c.KnownAccounts))
	for i, account := range c.KnownAccounts {
		account.Firebase = copyFirebase(account.Firebase)
		clone.KnownAccounts[i] = account
	}
	return clone
}

/*
Drop a default cluster that belonged to a DIFFERENT account.

MEASURED 2026-08-31: an operator signed in to a second account and every command without `--cid`
answered `Cluster <cid> not found in account <aid>`, naming the FIRST account's default. Cluster ids
are scoped to an account, so one carried across a sign-in is not stale, it is guaranteed wrong.

Re-authenticating the SAME account is not a change and keeps the default; people do that to refresh
a sign-in. A first sign-in has no previous account to contradict, so it keeps whatever is there.
*/
func (c *Config) forgetDefaultClusterOnAccountChange(accountID string) {
	if c.AccountID != "" && c.AccountID != accountID {
		c.DefaultClusterID = ""
	}
}

func configPath() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, configFileName), nil
}

// ErrConfigNotFound is returned when the config file doesn't exist AND
// no env-var fallback is in play. CI runners using RUNOS_API_KEY +
// RUNOS_ACCOUNT_ID + RUNOS_API_URL won't trip this.
// ErrConfigNotFound carries two recovery paths. The interactive path
// (`runos login`, which re-bootstraps a default config from the CDN
// before it runs: see cmd/root.go's PersistentPreRunE) is for human
// developers. The CI / credential path (RUNOS_API_URL + RUNOS_API_KEY +
// RUNOS_ACCOUNT_ID) is for runners with no on-disk config, using either
// a Personal Access Token or an Account API Key. I25-F: pre-fix only
// the interactive path was named, so a credential-driven CI user got
// pushed toward a Firebase login they didn't need. Story 343 / FCR2030
// (lesson cli-config-env-is-not-user-facing, finding 1100): the message
// used to say "CI / PAT" (misnaming the path for an Account API Key
// too) AND told a user to run 'runos config env <environment>' first,
// a local-dev affordance this repo's accepted lesson keeps out of every
// user-facing recovery hint. 'runos login' alone is the correct
// instruction: the command re-creates the config file itself.
var ErrConfigNotFound = fmt.Errorf("config not found. Run 'runos login' to sign in, or set RUNOS_API_URL + RUNOS_API_KEY + RUNOS_ACCOUNT_ID for CI and re-run")

// LoadLocal reads and parses the config file from disk and nothing else: no network, whatever the
// environment holds. A missing file is ErrConfigNotFound. Use it where a network wait is not
// acceptable (`runos vpn diagnose`); everything else wants Load.
func LoadLocal() (*Config, error) {
	path, err := configPath()
	if err != nil {
		return nil, err
	}
	return loadLocal(path)
}

func loadLocal(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, ErrConfigNotFound
	}
	if err != nil {
		return nil, err
	}
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}

// Load reads and parses the config file from disk. When the file is
// missing AND CI-style env vars (RUNOS_API_KEY) are set, returns an
// empty config the caller can populate from env via the Get* helpers
// — useful for headless CI where no on-disk config exists.
func Load() (*Config, error) {
	path, err := configPath()
	if err != nil {
		return nil, err
	}

	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		// CI fallback: a PAT-based caller doesn't need a local
		// config file or interactive `runos login`. Pull the
		// default environment's URLs from the CDN so the user only
		// needs to set RUNOS_API_KEY (and RUNOS_ACCOUNT_ID).
		//
		// We inline the CDN fetch rather than calling InitFromRemote
		// because that helper writes to disk. Returning an in-memory
		// Config keeps the CI runner's filesystem clean.
		//
		// CDN failure is non-fatal: return an empty Config and let
		// RUNOS_API_URL env var override (or surface the
		// "URL is empty" error downstream). Don't block the run on
		// a transient CDN hiccup.
		if os.Getenv("RUNOS_API_KEY") != "" {
			cfg := &Config{}
			if rc, rerr := FetchRemoteConfig(); rerr == nil {
				if env, ok := rc.Environments[rc.Default]; ok {
					cfg.ApplyEnvironment(rc.Default, env.Domains.Console, env.Domains.APIURL())
				}
			}
			return cfg, nil
		}
		return nil, ErrConfigNotFound
	}
	if err != nil {
		return nil, err
	}

	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, err
	}

	return &cfg, nil
}

// GetAccountID returns the account ID, preferring the RUNOS_ACCOUNT_ID
// env var. Used by every API-touching subcommand to find which account
// to address. CI runners using a PAT set this env var so the CLI
// doesn't need a local config with the field stamped in by `runos login`.
func (c *Config) GetAccountID() string {
	if envAID := os.Getenv("RUNOS_ACCOUNT_ID"); envAID != "" {
		return envAID
	}
	if c == nil {
		return ""
	}
	return c.AccountID
}

// GetConsoleURL returns the console URL, preferring the CONSOLE_URL environment variable.
// It has no user name or password (see withoutUserInfo).
func (c *Config) GetConsoleURL() string {
	if envURL := os.Getenv("CONSOLE_URL"); envURL != "" {
		return withoutUserInfo(envURL)
	}
	return withoutUserInfo(c.ConsoleURL)
}

// GetDefaultClusterID returns the default cluster ID, preferring the RUNOS_CLUSTER_ID environment variable.
func (c *Config) GetDefaultClusterID() string {
	if envCID := os.Getenv("RUNOS_CLUSTER_ID"); envCID != "" {
		return envCID
	}
	return c.DefaultClusterID
}

// Exists checks if the config file exists.
func Exists() bool {
	path, err := configPath()
	if err != nil {
		return false
	}
	_, err = os.Stat(path)
	return err == nil
}

// FetchRemoteConfig fetches the environment configuration from the CDN.
func FetchRemoteConfig() (*RemoteConfig, error) {
	if path := os.Getenv("RUNOS_ENVIRONMENTS_FILE"); path != "" {
		if !filepath.IsAbs(path) {
			return nil, fmt.Errorf("RUNOS_ENVIRONMENTS_FILE must be an absolute path")
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read private environment catalog: %w", err)
		}
		var rc RemoteConfig
		if err := json.Unmarshal(body, &rc); err != nil {
			return nil, fmt.Errorf("parse private environment catalog: %w", err)
		}
		if len(rc.Environments) == 0 || rc.Environments[rc.Default].Domains.APIURL() == "" {
			return nil, fmt.Errorf("private environment catalog requires environments and a usable default")
		}
		return &rc, nil
	}
	return FetchRemoteConfigWithin(10 * time.Second)
}

// FetchRemoteConfigWithin reads the CDN catalog with the given request timeout.
func FetchRemoteConfigWithin(timeout time.Duration) (*RemoteConfig, error) {
	if timeout <= 0 {
		return FetchRemoteConfigContext(context.Background())
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return FetchRemoteConfigContext(ctx)
}

// FetchRemoteConfigContext reads the CDN catalog with the caller's cancellation and deadline.
func FetchRemoteConfigContext(ctx context.Context) (*RemoteConfig, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, remoteConfigURL, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to prepare the catalog request: %w", err)
	}
	client := &http.Client{} // no CLI user agent: the CDN, not conductor
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch remote config: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("failed to fetch remote config (status %d)", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1*1024*1024))
	if err != nil {
		return nil, fmt.Errorf("failed to read remote config: %w", err)
	}

	var rc RemoteConfig
	if err := json.Unmarshal(body, &rc); err != nil {
		return nil, fmt.Errorf("failed to parse remote config: %w", err)
	}

	return &rc, nil
}

// InitFromRemote initializes a missing local config from the remote default environment.
func InitFromRemote() (*Config, error) {
	rc, err := FetchRemoteConfig()
	if err != nil {
		return nil, err
	}

	path, unlock, err := lockConfig()
	if err != nil {
		return nil, err
	}
	defer unlock()
	cfg, err := loadLocal(path)
	if !errors.Is(err, ErrConfigNotFound) {
		return cfg, err
	}
	cfg = &Config{}
	if err := configureRemoteEnv(cfg, rc, rc.Default); err != nil {
		return nil, err
	}
	if err := cfg.saveLocked(path); err != nil {
		return nil, fmt.Errorf("failed to save config: %w", err)
	}
	return cfg, nil
}

// InitFromRemoteEnv fetches the remote config and applies the named environment.
func InitFromRemoteEnv(envName string) (*Config, error) {
	rc, err := FetchRemoteConfig()
	if err != nil {
		return nil, err
	}

	return applyRemoteEnv(rc, envName)
}

// authNoticeWriter receives the one line that says an environment's issuer was refused. A var so a
// test reads it.
var authNoticeWriter io.Writer = os.Stderr

// applyRemoteEnv creates or updates the local config from a remote environment entry.
func applyRemoteEnv(rc *RemoteConfig, envName string) (*Config, error) {
	path, unlock, err := lockConfig()
	if err != nil {
		return nil, err
	}
	defer unlock()
	// The existing config keeps the sign-in. It is read under the lock of
	// the write, so a sign-in that another process publishes first stays.
	cfg, _ := loadLocal(path)
	if cfg == nil {
		cfg = &Config{}
	}
	if err := configureRemoteEnv(cfg, rc, envName); err != nil {
		return nil, err
	}
	if err := cfg.saveLocked(path); err != nil {
		return nil, fmt.Errorf("failed to save config: %w", err)
	}
	return cfg, nil
}

func configureRemoteEnv(cfg *Config, rc *RemoteConfig, envName string) error {
	env, ok := rc.Environments[envName]
	if !ok {
		// List available environments in error message
		var available []string
		for k := range rc.Environments {
			available = append(available, k)
		}
		sort.Strings(available)
		return fmt.Errorf("unknown environment: %s (available: %v)", envName, available)
	}
	cfg.ApplyEnvironment(envName, env.Domains.Console, env.Domains.APIURL())
	if err := cfg.ApplyEnvironmentAuth(env.Auth); err != nil {
		fmt.Fprintf(authNoticeWriter, "Note: the %s environment names an identity-service issuer this CLI will not use (%v). Signing in through Firebase.\n", envName, err)
	}
	return nil
}
