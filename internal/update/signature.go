package update

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

// The identity that the build attestation of a release must carry: the
// release workflow of the CLI repository, signed through the OIDC issuer of
// GitHub. The installers and the release validator use the same values.
const (
	attestRepo       = "runos-official/cli"
	attestSANRegex   = `^https://github\.com/runos-official/cli/\.github/workflows/[^@]+@.+$`
	attestOIDCIssuer = "https://token.actions.githubusercontent.com"
	// attestTimeout is longer than any answer of gh with a network.
	attestTimeout = 2 * time.Minute
	// ghNoSignIn is the exit code of gh when there is no sign-in.
	ghNoSignIn = 4
)

// attestationNotRun matches what gh prints when it could not do the check.
// Keep it equal to attestation_not_run in installer/cli-install.sh. The
// installer tests run both against one table.
var attestationNotRun = regexp.MustCompile(`HTTP 401|HTTP 429|HTTP 5[0-9][0-9]|(returned|http) status code:? 5[0-9][0-9]|rate limit` +
	`|Proxy Authentication Required|error connecting to|dial tcp|read tcp|write tcp|proxyconnect tcp|no such host|connection refused|connection reset by peer` +
	`|network is unreachable|no route to host|i/o timeout|TLS handshake timeout|Client[.]Timeout exceeded` +
	`|no valid Sigstore verifiers could be initialized|public good verifier is not available`)

// VerifySignature asks the GitHub CLI whether the release workflow of RunOS
// built the archive, by the rule of the installers (FCR 3919). When gh is
// there, it must say yes. The update goes on without a yes only when the
// check could not run: gh is absent, too old or not signed in, or the
// network or GitHub is down. The digests already pin the archive for that
// case. Any other answer is an error, also one that this code does not know.
func VerifySignature(archivePath, version string, progress io.Writer) error {
	gh, err := exec.LookPath("gh")
	if err != nil {
		warnNoSignature(progress, "the GitHub CLI ('gh') is not installed")
		return nil
	}
	// gh before 2.49 answers "unknown command". A gh that fails in another
	// way is not too old: it goes on to the check, and that stops.
	if code, help := runGH(gh, "attestation", "verify", "--help"); code != 0 && strings.Contains(help, "unknown command") {
		warnNoSignature(progress, "this 'gh' is too old for 'attestation verify' (need gh >= 2.49)")
		return nil
	}
	code, answer := runGH(gh, "attestation", "verify", archivePath, "--format", "json",
		"--repo", attestRepo, "--cert-identity-regex", attestSANRegex, "--cert-oidc-issuer", attestOIDCIssuer)
	switch {
	// The exit code alone is no yes: gh 2.61.0 to 2.66.1 can end with 0
	// without a check (CVE-2025-25204).
	case code == 0 && strings.Contains(answer, `"verificationResult"`):
		fmt.Fprintln(progress, "Verified the build signature of the release (gh attestation verify).")
		return nil
	case code == ghNoSignIn, code != 0 && attestationNotRun.MatchString(answer):
		warnNoSignature(progress, fmt.Sprintf("gh could not complete the check (%s)", firstLine(answer)))
		return nil
	}
	fmt.Fprintln(progress, shorten(strings.TrimSpace(answer)))
	return fmt.Errorf("the update was not installed: the GitHub CLI did not confirm that RunOS signed v%s. Update the GitHub CLI (gh) and run `runos update` again. If it stops again, do not use this release and tell RunOS support", version)
}

// runGH returns the exit code of gh and all that it printed. A gh that does
// not start is a failure of its own, never a yes.
func runGH(gh string, args ...string) (int, string) {
	ctx, cancel := context.WithTimeout(context.Background(), attestTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, gh, args...)
	// Someone who works with a GitHub Enterprise server must ask github.com here.
	cmd.Env = append(os.Environ(), "GH_HOST=github.com")
	cmd.WaitDelay = 5 * time.Second // a child of gh can keep the pipe open
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		return 1, "i/o timeout: gh gave no answer in " + attestTimeout.String()
	}
	var exit *exec.ExitError
	switch {
	case err == nil:
		return 0, string(out)
	case errors.As(err, &exit):
		return exit.ExitCode(), string(out)
	default:
		return 1, err.Error()
	}
}

func warnNoSignature(progress io.Writer, reason string) {
	fmt.Fprintf(progress, "Warning: the signature of the release was not checked: %s.\n"+
		"  The digest of the archive matches the RunOS registry, so the update goes on. For the\n"+
		"  signature check, install a recent GitHub CLI (gh >= 2.49) and sign in with 'gh auth login'.\n", reason)
}

// firstLine returns the first line of text that is not empty.
func firstLine(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	return line
}

// shorten cuts a long answer of gh. Its verdict is at one of the two ends.
func shorten(text string) string {
	const end = 2000
	if len(text) <= 2*end {
		return text
	}
	return text[:end] + "\n...\n" + text[len(text)-end:]
}
