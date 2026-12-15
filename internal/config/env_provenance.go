package config

import "strings"

// AuthIssuerFirebase is the `config set auth-issuer` value that selects the Firebase sign-in.
const AuthIssuerFirebase = "firebase"

/*
Preset provenance (FCR 3277).

`config env <name>` writes an environment's URLs and its issuer. Before this, only the API URL was
remembered, so `config set api-url` and `config set console-url` moved the CLI to another
environment and left the issuer of the first one in force: `runos login` then asked the OLD
environment's identity service for an approval link.

The preset's three values are recorded (EnvAPIURL, EnvConsoleURL, EnvAuthIssuer). A URL setter that
moves away from the preset clears an issuer that the preset wrote, because that issuer no longer
belongs to the URLs. It never clears an issuer the person chose (AuthIssuerExplicit). EnvAuthIssuer
stays after the clear: it is the record that tells "the issuer was cleared because the URLs moved"
(CheckEnvironmentConsistency, case a) from "this environment signs in through Firebase".
*/

// NeedsCatalogToClearIssuer reports whether a URL setter needs the CDN catalog to decide about the
// issuer: only a profile written before the provenance fields existed, which holds an issuer that
// nobody chose.
func (c *Config) NeedsCatalogToClearIssuer() bool {
	return c.AuthIssuer != "" && !c.AuthIssuerExplicit && c.EnvAuthIssuer == ""
}

// SetAPIURL records a new API URL, keeping the environment label ONLY when the URL is still the
// one that environment wrote. Callers use this instead of assigning ConductorURL directly, so the
// label cannot be left describing an environment the CLI no longer talks to.
//
// The comparison is against EnvAPIURL rather than the current ConductorURL, which is what heals a
// config written before EnvAPIURL existed: there the CLI has no evidence the label holds, so any
// `config set api-url` on it reports `custom` from then on.
//
// It reports whether it cleared an inherited issuer. catalog is the CDN catalog; it may be nil, and
// is read only for a legacy profile (see NeedsCatalogToClearIssuer).
func (c *Config) SetAPIURL(url string, catalog *RemoteConfig) (clearedIssuer bool) {
	if url != c.EnvAPIURL {
		clearedIssuer = c.clearInheritedIssuer(catalog)
		c.Env = EnvCustom
		c.EnvAPIURL = ""
	}
	c.ConductorURL = url
	return clearedIssuer
}

// SetConsoleURL is SetAPIURL for the Console URL. A legacy profile has no recorded Console URL, so
// there the current one stands for the preset value.
func (c *Config) SetConsoleURL(url string, catalog *RemoteConfig) (clearedIssuer bool) {
	preset := c.EnvConsoleURL
	if preset == "" {
		preset = c.ConsoleURL
	}
	if url != preset {
		clearedIssuer = c.clearInheritedIssuer(catalog)
		c.Env = EnvCustom
		c.EnvConsoleURL = ""
	}
	c.ConsoleURL = url
	return clearedIssuer
}

// SetAuthIssuer records the issuer the person chose: an issuer URL, or AuthIssuerFirebase. It is
// explicit, so a later URL setter keeps it and the sign-in refresh never replaces it.
func (c *Config) SetAuthIssuer(value string) {
	c.AuthIssuerExplicit = true
	c.AuthIssuer = ""
	if strings.TrimSpace(value) != AuthIssuerFirebase {
		c.AuthIssuer = CanonicalIssuer(value)
	}
}

// issuerDiffersFromPreset reports whether the issuer in force is not the one the environment wrote.
// A profile with no recorded preset issuer (a Firebase preset, or a legacy profile) has nothing to
// differ from, except an issuer the person chose where the preset has none.
func (c *Config) issuerDiffersFromPreset() bool {
	if c.AuthIssuerExplicit {
		return CanonicalIssuer(c.AuthIssuer) != c.EnvAuthIssuer
	}
	return c.EnvAuthIssuer != "" && c.AuthIssuer != c.EnvAuthIssuer
}

// clearInheritedIssuer clears the issuer when there is affirmative evidence that the preset wrote
// it, and reports whether it did. An explicit issuer, an empty one, and an issuer that cannot be
// shown to be the preset's all stay: the login gate decides about those.
func (c *Config) clearInheritedIssuer(catalog *RemoteConfig) bool {
	if c.AuthIssuer == "" || c.AuthIssuerExplicit {
		return false
	}
	if c.EnvAuthIssuer != "" {
		if CanonicalIssuer(c.AuthIssuer) != c.EnvAuthIssuer {
			return false
		}
	} else {
		if !c.legacyIssuerIsPreset(catalog) {
			return false
		}
		c.EnvAuthIssuer = CanonicalIssuer(c.AuthIssuer)
	}
	c.AuthIssuer = ""
	return true
}

// legacyIssuerIsPreset is the evidence for a profile with no provenance: the issuer equals the
// issuer the CDN catalog names for the profile's environment. That environment is the recorded
// label when the catalog has it, else the one entry whose Console and API URLs the profile holds.
func (c *Config) legacyIssuerIsPreset(catalog *RemoteConfig) bool {
	if catalog == nil {
		return false
	}
	entry, ok := catalog.Environments[c.Env]
	if !ok {
		entry, ok = catalogEntryForURLs(catalog, c.ConsoleURL, c.ConductorURL)
	}
	if !ok {
		return false
	}
	preset := catalogIssuer(entry)
	return preset != "" && preset == CanonicalIssuer(c.AuthIssuer)
}

// catalogEntryForURLs returns the one catalog entry with exactly these URLs.
func catalogEntryForURLs(catalog *RemoteConfig, consoleURL, apiURL string) (RemoteEnvironment, bool) {
	var found RemoteEnvironment
	n := 0
	for _, env := range catalog.Environments {
		if env.Domains.Console == consoleURL && env.Domains.APIURL() == apiURL {
			found = env
			n++
		}
	}
	return found, n == 1
}

// catalogIssuer is the canonical issuer a catalog entry names, or "" when it names none that the
// CLI would use (ApplyEnvironmentAuth applies the same rule).
func catalogIssuer(env RemoteEnvironment) string {
	if env.Auth.Provider != AuthProviderRoid || ValidateIssuer(env.Auth.Issuer) != nil {
		return ""
	}
	return CanonicalIssuer(env.Auth.Issuer)
}
