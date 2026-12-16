package config

import "os"

// The `env` label was reported as fact when it was only a memory (goal 21, B3).
//
// `runos config env <name>` writes the environment's URLs and stamps its name into `env`.
// Nothing after that kept the two in step: `runos config set api-url http://localhost:3025`
// changed where every call went and left the label saying `beta`, and so did an RUNOS_API_URL
// override. `runos config get` then reported an environment name beside URLs belonging to a
// different one, which is worse than reporting nothing, because an operator checking which
// environment they are pointed at reads that line and believes it.
//
// The label is only true while the URLs are the ones the environment wrote, so the two are
// kept together: writing a diverging URL clears the label to `custom`, and an env-var override
// reports `custom` without touching the file.

// EnvCustom is the environment label for URLs that no `runos config env
// <name>` wrote: a local development endpoint, an override, or a URL set
// by hand.
const EnvCustom = "custom"

// GetEnv returns the environment label that matches the URLs and issuer actually in force,
// rather than the last one `config env` stamped in.
//
// The label stops being true when:
//
//   - RUNOS_API_URL or CONSOLE_URL overrides the stored URL for this process,
//   - a stored URL is not the one the environment wrote (EnvAPIURL, EnvConsoleURL),
//   - the issuer is not the one the environment wrote (EnvAuthIssuer), or the person chose one
//     that differs from it,
//   - no environment was ever applied.
//
// One case it cannot judge: a config written before the provenance fields were recorded has
// nothing to compare against, so the stored label is reported as-is. The next `config env <name>`
// or URL setter records them and the check becomes exact.
func (c *Config) GetEnv() string {
	if c == nil {
		return ""
	}
	if envURL := os.Getenv("RUNOS_API_URL"); envURL != "" && envURL != c.ConductorURL {
		return EnvCustom
	}
	if envURL := os.Getenv("CONSOLE_URL"); envURL != "" && envURL != c.ConsoleURL {
		return EnvCustom
	}
	if c.Env == "" {
		return EnvCustom
	}
	if c.EnvAPIURL != "" && c.EnvAPIURL != c.ConductorURL {
		return EnvCustom
	}
	if c.EnvConsoleURL != "" && c.EnvConsoleURL != c.ConsoleURL {
		return EnvCustom
	}
	if c.issuerDiffersFromPreset() {
		return EnvCustom
	}
	return c.Env
}

// ApplyEnvironment records the URLs a named environment wrote, so a
// later divergence is detectable. Used by applyRemoteEnv.
func (c *Config) ApplyEnvironment(name, consoleURL, apiURL string) {
	c.Env = name
	c.ConsoleURL = consoleURL
	c.ConductorURL = apiURL
	c.EnvAPIURL = apiURL
	c.EnvConsoleURL = consoleURL
}
