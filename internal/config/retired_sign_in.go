package config

import "encoding/json"

/*
The sign-in of an older CLI.

Older versions kept a refresh token of a sign-in service that RunOS no longer uses, for the active
account and for each known account. No field reads it now, so the next save removes it from the file.
The reader only remembers that it was there. Then a person who upgrades is told to sign in again,
and not that they never signed in.
*/
type retiredSignIn struct {
	RefreshToken string `json:"refresh_token"`
}

// parseConfig reads a config file. Every reader goes through it.
func parseConfig(data []byte) (*Config, error) {
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, err
	}
	var old retiredSignIn
	// The file parsed above. A refresh_token of another type is no sign-in.
	if json.Unmarshal(data, &old) == nil {
		cfg.hadRetiredSignIn = old.RefreshToken != ""
	}
	cfg.dropRetiredIssuerChoice()
	return &cfg, nil
}

// HadRetiredSignIn reports whether the file held a sign-in of an older CLI. It opens nothing.
func (c *Config) HadRetiredSignIn() bool { return c != nil && c.hadRetiredSignIn }

/*
dropRetiredIssuerChoice ends the choice of the older sign-in, which a config records as an issuer that
the person chose and that is empty. On the URLs of its environment the profile gets the issuer of that
environment back. On other URLs the issuer stays empty, and the next sign-in fills it or names the step.
*/
func (c *Config) dropRetiredIssuerChoice() {
	if !c.AuthIssuerExplicit || c.AuthIssuer != "" {
		return
	}
	c.AuthIssuerExplicit = false
	if c.EnvAuthIssuer != "" && c.EnvAPIURL == c.ConductorURL && c.EnvConsoleURL == c.ConsoleURL {
		c.AuthIssuer = c.EnvAuthIssuer
	}
}
