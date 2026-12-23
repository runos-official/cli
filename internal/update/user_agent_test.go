package update

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/api"
	"github.com/runos-official/cli/internal/api/apitest"
)

// registryKnows answers the digest registry's host with a digest, so that an update goes on to the
// release host. It hands every request to seen first.
type registryKnows struct{ seen http.RoundTripper }

func (k registryKnows) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := k.seen.RoundTrip(r)
	if err == nil && r.URL.Host == "runoscdn.com" {
		resp.StatusCode = http.StatusOK
		resp.Body = io.NopCloser(strings.NewReader(strings.Repeat("0", 64)))
	}
	return resp, err
}

// The version check goes to RunOS and announces the CLI; the digest and the binary come from public
// hosts, which must not see it.
func TestOnlyTheRunOSCallAnnouncesTheCLIVersion(t *testing.T) {
	seen := apitest.Record(t)
	http.DefaultTransport = registryKnows{seen}
	t.Cleanup(func() { http.DefaultTransport = seen })
	u := &Updater{baseURL: "https://api.example.test", httpClient: &http.Client{Transport: api.NewTransport()}, progress: io.Discard}

	_ = u.DownloadAndInstall("1.2.3")
	for _, s := range seen.Sent() {
		if s.CarriesCLIVersion() {
			t.Fatalf("the release download to %s carried the CLI user agent %q", s.Host, s.UserAgent)
		}
	}
	if n := len(seen.Sent()); n == 0 || seen.Sent()[n-1].Host != "github.com" {
		t.Fatalf("setup: the download did not go out as expected: %v", seen.Sent())
	}

	req, _ := http.NewRequest(http.MethodGet, "https://api.example.test/x", nil)
	_, _ = u.httpClient.Do(req)
	last := seen.Sent()[len(seen.Sent())-1]
	if !last.CarriesCLIVersion() {
		t.Fatalf("the call to RunOS carried %q, want the CLI user agent", last.UserAgent)
	}
}
