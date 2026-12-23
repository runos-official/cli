package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
)

// GetAPIURL returns the selected API URL and warns about an insecure scheme.
func (c *Config) GetAPIURL() string {
	u := c.GetAPIURLQuiet()
	if u != "" && ValidateTransportURL(u) != nil {
		fmt.Fprintf(os.Stderr, "Warning: API URL uses non-HTTPS scheme: %s\n", rejectedAddress(u))
	}
	return u
}

// GetAPIURLQuiet selects the same URL for advisory reads that must print no warnings. It has no
// user name or password (see WithoutUserInfo).
func (c *Config) GetAPIURLQuiet() string {
	if envURL := os.Getenv("RUNOS_API_URL"); envURL != "" {
		return WithoutUserInfo(envURL)
	}
	return WithoutUserInfo(c.ConductorURL)
}

/*
ValidateTransportURL accepts a URL that the CLI may send a credential to: https, or plain http on
a loopback host for a server on this machine (FCR 1577). The CLI sends the account credential to
the API URL on every call, so plain http to any other host carries it in clear.
*/
func ValidateTransportURL(value string) error {
	u, err := url.Parse(value)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return fmt.Errorf("must be a URL with scheme and host, and use https (got %q)", rejectedAddress(value))
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme == "https" || scheme == "http" && isLoopbackHost(u.Hostname()) {
		return nil
	}
	return fmt.Errorf("must use https (plain http is allowed only on localhost, 127.0.0.1 or ::1); got %q", rejectedAddress(value))
}

// ValidateSessionURL accepts the address of a session that the CLI may send a session pass to: wss,
// or ws on a loopback host. The pass is a credential, so it never travels in clear (FCR 1144). The
// error does not repeat the address, because an address can hold a secret.
func ValidateSessionURL(value string) error {
	u, err := url.Parse(value)
	if err != nil || u.Host == "" {
		return errors.New("the server sent a session address that is not valid")
	}
	switch strings.ToLower(u.Scheme) {
	case "wss", "https":
		return nil
	case "ws", "http":
		if isLoopbackHost(u.Hostname()) {
			return nil
		}
	}
	return errors.New("the server sent a session address that is not encrypted, so the session pass was not sent")
}

/*
CheckAPIURLTransport refuses the selected API URL when it fails ValidateTransportURL. RUNOS_API_URL
used to bypass every check, so the check runs on the URL in force, whatever its source. The error
names the source, so the person knows what to change. A nil config checks the environment only.
*/
func CheckAPIURLTransport(c *Config) error {
	source, value := "RUNOS_API_URL", os.Getenv("RUNOS_API_URL")
	if value == "" && c != nil {
		source, value = "api-url", c.ConductorURL
	}
	if value == "" {
		return nil
	}
	if err := ValidateTransportURL(value); err != nil {
		return fmt.Errorf("%s %w", source, err)
	}
	return nil
}

// isLoopbackHost reports whether host names this machine. The list is exact on purpose: a name
// such as localhost.example.com resolves wherever its owner says.
func isLoopbackHost(host string) bool {
	host = strings.ToLower(host)
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}
