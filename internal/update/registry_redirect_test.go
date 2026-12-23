package update

import (
	"net/http"
	"net/url"
	"testing"
)

// FCR 3910: a digest that arrives over plain http comes from whoever is on the network.
func TestTheRegistryIsNeverReadOverADowngradedConnection(t *testing.T) {
	step := func(raw string) *http.Request {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		return &http.Request{URL: u}
	}
	ten := make([]*http.Request, 10)
	for i := range ten {
		ten[i] = step("https://a.example.test")
	}
	for _, tc := range []struct {
		name    string
		to      string
		via     []*http.Request
		refused bool
	}{
		{"https to https", "https://b.example.test", ten[:1], false},
		{"https to http", "http://b.example.test", ten[:1], true},
		{"https to http after a good step", "http://b.example.test", ten[:3], true},
		{"http stays http, for a registry of a test", "http://b.example.test", []*http.Request{step("http://a.example.test")}, false},
		{"a loop", "https://b.example.test", ten, true},
	} {
		if err := refuseDowngrade(step(tc.to), tc.via); (err != nil) != tc.refused {
			t.Errorf("%s: err = %v, want refused %v", tc.name, err, tc.refused)
		}
	}
	// The function counts only when the registry read uses it.
	t.Run("the registry read uses it", func(t *testing.T) {
		previous := registryBaseURL
		registryBaseURL = "https://registry.example.test"
		t.Cleanup(func() { registryBaseURL = previous })
		plain := false
		u := &Updater{httpClient: &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
			if r.URL.Scheme == "http" {
				plain = true
				return &http.Response{StatusCode: http.StatusNotFound, Body: http.NoBody, Request: r}, nil
			}
			return &http.Response{StatusCode: http.StatusFound, Header: http.Header{"Location": {"http://other.example.test/x"}}, Body: http.NoBody, Request: r}, nil
		})}}
		if digest, err := u.registryDigest("1.2.3", "linux", "amd64"); err == nil || plain {
			t.Errorf("digest %q, err %v, plain http request sent: %v", digest, err, plain)
		}
	})
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
