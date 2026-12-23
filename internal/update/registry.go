package update

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"

	"github.com/runos-official/cli/internal/api"
)

// registryBaseURL is the RunOS digest registry, which the installer reads too. Only the release
// validator writes it, after it verified where an archive was built. A var only so a test can
// point it at a fake registry; nothing else assigns it.
var registryBaseURL = "https://runoscdn.com/cli/validated"

var sha256Hex = regexp.MustCompile(`^[0-9a-f]{64}$`)

// registryDigest returns the sha256 that the registry holds for the archive of a version on a
// platform. A registry that does not answer, does not know the version, or answers with something
// else is an error: the caller installs nothing (FCR 3910).
func (u *Updater) registryDigest(version, osName, arch string) (string, error) {
	client := api.WithoutVersion(u.httpClient) // a public host, not the API
	client.CheckRedirect = refuseDowngrade
	resp, err := client.Get(fmt.Sprintf("%s/v%s/runos-%s-%s.sha256", registryBaseURL, version, osName, arch))
	if err != nil {
		return "", fmt.Errorf("the RunOS digest registry did not answer: %w", err)
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return "", fmt.Errorf("the RunOS digest registry has no digest for version %s on %s-%s, so the release is not verified yet. Try again later", version, osName, arch)
	default:
		return "", fmt.Errorf("the RunOS digest registry did not give a digest for version %s (status %d). Try again later", version, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1024))
	if err != nil {
		return "", fmt.Errorf("the RunOS digest registry did not answer in full: %w", err)
	}
	digest := strings.ToLower(strings.TrimSpace(string(body)))
	if !sha256Hex.MatchString(digest) {
		return "", fmt.Errorf("the answer of the RunOS digest registry for version %s is not a digest. A proxy or a wifi sign-in page can cause this", version)
	}
	return digest, nil
}

// refuseDowngrade follows redirects, but never from https to another scheme: the digest would then
// come from whoever is on the network.
func refuseDowngrade(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("stopped after 10 redirects")
	}
	if via[len(via)-1].URL.Scheme == "https" && req.URL.Scheme != "https" {
		return errors.New("refused a redirect from https to " + req.URL.Scheme)
	}
	return nil
}
