package config

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"
)

/*
The environment consistency gate (FCR 3277).

A profile has three URLs that must name ONE environment: the API URL, the Console URL and the
sign-in issuer. Each setter and each environment variable can move one of them alone, and a sign-in
that follows a mixed profile asks one environment's identity service for an approval link that the
person then opens in another's Console. No server can see that: each request reaches one
environment. The check is on this machine, before any request.

CheckEnvironmentConsistency is the one decision function. It is pure: it reads the config and the
two URL environment variables and makes no request. `runos login` runs it twice. The local stage
needs nothing but the config and runs before any network work, so it refuses before the CDN is
read. The full stage runs after the issuer refresh has had its chance to fill an empty issuer from
the catalog, and adds the case that needs that answer.
*/

// ConsistencyStage selects which cases CheckEnvironmentConsistency decides.
type ConsistencyStage int

const (
	// ConsistencyLocal decides the cases that need no catalog: MismatchOverride, MismatchIssuer and
	// MismatchURLs.
	ConsistencyLocal ConsistencyStage = iota
	// ConsistencyFull adds MismatchClearedIssuer. Call it after the issuer refresh.
	ConsistencyFull
)

// MismatchCase names why a profile was refused.
type MismatchCase string

const (
	// MismatchClearedIssuer (case a): a custom URL cleared the issuer the preset wrote, and nothing
	// replaced it. The catalog has no unique entry for the URLs and the person chose no issuer.
	MismatchClearedIssuer MismatchCase = "cleared_issuer"
	// MismatchOverride (case b): an issuer the preset wrote, while RUNOS_API_URL or CONSOLE_URL
	// points somewhere else.
	MismatchOverride MismatchCase = "override"
	// MismatchIssuer (case c): a remote HTTPS issuer of another environment than the api-url or the
	// console-url in force.
	MismatchIssuer MismatchCase = "issuer"
	// MismatchURLs (case d): remote HTTPS api-url and console-url of different environments.
	MismatchURLs MismatchCase = "urls"
	// MismatchApprovalOrigin: the approval link the issuer returned is not on the Console origin.
	MismatchApprovalOrigin MismatchCase = "approval_origin"
)

// EnvironmentMismatch is a refusal. Its text names the conflicting URLs and the fix.
type EnvironmentMismatch struct {
	Case MismatchCase
	// Summary says what is wrong, in one sentence.
	Summary string
	// URLs are the conflicting URLs, in the order Details lists them.
	URLs []string
	// Details is one "name: url" line per conflicting value.
	Details []string
	// Fix is the exact command, or the exact choice, that makes the profile consistent.
	Fix string
}

// Error implements error.
func (e *EnvironmentMismatch) Error() string {
	var b strings.Builder
	b.WriteString(e.Summary)
	for _, line := range e.Details {
		b.WriteString("\n  " + line)
	}
	b.WriteString("\nFix: " + e.Fix)
	return b.String()
}

func newMismatch(c MismatchCase, summary, fix string, pairs ...string) *EnvironmentMismatch {
	m := &EnvironmentMismatch{Case: c, Summary: summary, Fix: fix}
	for i := 0; i+1 < len(pairs); i += 2 {
		address := PrintedAddress(pairs[i+1])
		m.Details = append(m.Details, pairs[i]+": "+address)
		m.URLs = append(m.URLs, address)
	}
	return m
}

const (
	stopsBefore       = "the sign-in stops before it asks any server for an approval"
	fixIssuerFirebase = "runos config set auth-issuer firebase"
	fixIssuerURL      = "runos config set auth-issuer <issuer-url>"
)

// effectiveURL is a URL in force and where it comes from. variable is the environment variable
// that sets it, or "" when it is the saved value. A fix that edits the saved profile does nothing
// while a variable is set, because the variable wins, so the fix must name the variable.
type effectiveURL struct {
	name     string // "api-url" or "console-url"
	value    string
	variable string
}

func effectiveURLs(c *Config) (api, console effectiveURL) {
	api = effectiveURL{name: "api-url", value: c.GetAPIURLQuiet()}
	if os.Getenv("RUNOS_API_URL") != "" {
		api.variable = "RUNOS_API_URL"
	}
	console = effectiveURL{name: "console-url", value: c.GetConsoleURL()}
	if os.Getenv("CONSOLE_URL") != "" {
		console.variable = "CONSOLE_URL"
	}
	return api, console
}

// fix names the step that changes this URL: the variable to unset or correct when one is in force,
// else the config command. meaning says which URL is right.
func (u effectiveURL) fix(meaning string) string {
	if u.variable != "" {
		return fmt.Sprintf("unset %s, or set it to %s", u.variable, meaning)
	}
	return fmt.Sprintf("runos config set %s <url>  (%s)", u.name, meaning)
}

// fixOptions lays the ways to fix a profile out one per line, so the person reads the command to
// run instead of a sentence that carries it.
func fixOptions(options ...string) string {
	return strings.Join(options, "\n  or ")
}

// CheckEnvironmentConsistency returns nil for a consistent profile, or the first refusal.
func CheckEnvironmentConsistency(c *Config, stage ConsistencyStage) *EnvironmentMismatch {
	if c == nil {
		return nil
	}
	if m := checkOverrides(c); m != nil {
		return m
	}
	api, console := effectiveURLs(c)
	if m := checkIssuerEnvironment(c.AuthIssuer, api, console); m != nil {
		return m
	}
	if m := checkURLsAgree(api, console); m != nil {
		return m
	}
	if stage == ConsistencyFull {
		return checkClearedIssuer(c, api.value, console.value)
	}
	return nil
}

// checkOverrides is case b. An issuer the person chose is the person's to keep.
func checkOverrides(c *Config) *EnvironmentMismatch {
	if c.AuthIssuer == "" || c.AuthIssuerExplicit {
		return nil
	}
	for _, o := range []struct{ name, stored, label string }{
		{"RUNOS_API_URL", c.ConductorURL, "api-url"},
		{"CONSOLE_URL", c.ConsoleURL, "console-url"},
	} {
		value := os.Getenv(o.name)
		if value == "" || value == o.stored {
			continue
		}
		return newMismatch(MismatchOverride,
			fmt.Sprintf("%s points to another environment than the sign-in issuer of this profile; %s.", o.name, stopsBefore),
			fixOptions("unset "+o.name,
				fixIssuerURL+"  (the issuer of the environment "+o.name+" names)",
				fixIssuerFirebase),
			o.name, value, o.label+" (stored)", o.stored, "auth-issuer", c.AuthIssuer)
	}
	return nil
}

// checkIssuerEnvironment is case c.
func checkIssuerEnvironment(issuer string, api, console effectiveURL) *EnvironmentMismatch {
	if !isRemoteHTTPS(issuer) {
		return nil
	}
	pairs := []string{"auth-issuer", issuer}
	options := []string{fixIssuerURL + "  (the issuer of the environment of the URLs)", fixIssuerFirebase}
	for _, u := range []effectiveURL{api, console} {
		if u.value == "" || !isLoopbackURL(u.value) && !(isRemoteHTTPS(u.value) && parentDomain(u.value) != parentDomain(issuer)) {
			continue
		}
		pairs = append(pairs, u.name, u.value)
		options = append(options, u.fix("the URL of the issuer's environment"))
	}
	if len(pairs) == 2 {
		return nil
	}
	return newMismatch(MismatchIssuer,
		fmt.Sprintf("The sign-in issuer belongs to another environment than the URLs of this profile; %s.", stopsBefore),
		fixOptions(options...),
		pairs...)
}

// CheckAPIAndConsoleAgree is case d alone, for a sign-in that uses the API and the Console and not
// the issuer: the browser sign-in of `runos account switch` and `runos account add`.
func CheckAPIAndConsoleAgree(c *Config) *EnvironmentMismatch {
	if c == nil {
		return nil
	}
	return checkURLsAgree(effectiveURLs(c))
}

// checkURLsAgree is case d.
func checkURLsAgree(api, console effectiveURL) *EnvironmentMismatch {
	if !isRemoteHTTPS(api.value) || !isRemoteHTTPS(console.value) || parentDomain(api.value) == parentDomain(console.value) {
		return nil
	}
	return newMismatch(MismatchURLs,
		fmt.Sprintf("The api-url and the console-url belong to different environments; %s.", stopsBefore),
		fixOptions(console.fix("the Console of the api-url's environment"),
			api.fix("the API of the console-url's environment")),
		"api-url", api.value, "console-url", console.value)
}

// checkClearedIssuer is case a. The caller ran the issuer refresh first, so an empty issuer here
// means the catalog named none for these URLs.
func checkClearedIssuer(c *Config, api, console string) *EnvironmentMismatch {
	if c.AuthIssuer != "" || c.AuthIssuerExplicit || c.EnvAuthIssuer == "" || c.GetEnv() != EnvCustom {
		return nil
	}
	return newMismatch(MismatchClearedIssuer,
		fmt.Sprintf("These URLs moved away from the environment whose sign-in issuer this profile held, and no issuer was chosen for them; %s.", stopsBefore),
		fixOptions(fixIssuerURL+"  (the issuer of the environment of the URLs)", fixIssuerFirebase),
		"api-url", api, "console-url", console, "cleared auth-issuer", c.EnvAuthIssuer)
}

// CheckApprovalOrigin refuses an approval link that is not on the Console origin. It judges only
// when the issuer and the Console URL are both remote HTTPS: a local development setup may serve
// the approval page from anywhere. A link that is empty is not judged. A link that does not parse
// to a host cannot be shown to be on the Console, so it is refused.
func CheckApprovalOrigin(issuer, consoleURL string, links ...string) *EnvironmentMismatch {
	if !isRemoteHTTPS(issuer) || !isRemoteHTTPS(consoleURL) {
		return nil
	}
	want := originOf(consoleURL)
	for _, link := range links {
		if link == "" || originOf(link) == want {
			continue
		}
		return newMismatch(MismatchApprovalOrigin,
			"The identity service returned an approval link that is not on the Console of this profile. The sign-in was stopped before any code was shown or browser opened.",
			fixOptions(fixIssuerURL+"  (the issuer of the console-url's environment)",
				consoleFix(),
				fixIssuerFirebase),
			"console-url", consoleURL, "auth-issuer", issuer)
	}
	return nil
}

// consoleFix is the step that changes the Console URL in force: CONSOLE_URL wins over the saved one.
func consoleFix() string {
	u := effectiveURL{name: "console-url"}
	if os.Getenv("CONSOLE_URL") != "" {
		u.variable = "CONSOLE_URL"
	}
	return u.fix("the Console of the issuer's environment")
}

// isRemoteHTTPS reports whether raw is an https URL on a host that is not this machine.
func isRemoteHTTPS(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	return err == nil && strings.EqualFold(u.Scheme, "https") && u.Hostname() != "" && !isLoopbackHost(u.Hostname())
}

func isLoopbackURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	return err == nil && isLoopbackHost(u.Hostname())
}

// parentDomain names the environment of a URL: the host without its port, in lower case, minus the
// leading service label when the host has three labels or more. An IP literal keeps its address.
func parentDomain(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	if net.ParseIP(host) != nil {
		return host
	}
	labels := strings.Split(host, ".")
	if len(labels) >= 3 {
		return strings.Join(labels[1:], ".")
	}
	return host
}

// originOf is scheme, host and port in one comparable form, with the scheme's default port filled
// in. It is empty for a URL with no host.
func originOf(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Hostname() == "" {
		return ""
	}
	scheme := strings.ToLower(u.Scheme)
	port := u.Port()
	if port == "" {
		port = map[string]string{"https": "443", "http": "80"}[scheme]
	}
	return scheme + "://" + strings.ToLower(u.Hostname()) + ":" + port
}
