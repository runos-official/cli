package roidauth

import (
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/runos-official/cli/internal/api"
	"github.com/runos-official/cli/internal/config"
)

// DiscoveryPath is where an issuer publishes its OpenID discovery document.
const DiscoveryPath = "/.well-known/openid-configuration"

// Discovery is what a sign-in takes from the discovery document of the issuer.
type Discovery struct {
	// BrowserSignIn says that the sign-in service announces the new ways to sign in through a
	// browser: an address that holds no code, and a return to this computer.
	BrowserSignIn bool
}

/*
CheckIssuer asks the issuer for its discovery document. It succeeds only when the answer is one this
CLI can sign in against.

It exists so that a person is not sent to a service that does not answer, and so that the CLI knows
which address to show. The check runs before every browser sign-in (see cmd/login_roid_gate.go).

The issuer must be one the sign-in itself would accept (config.ValidateIssuer): https, or http on a
loopback host, an origin with no path or credentials. The check refuses anything else before it
opens a connection.

The document must name the same issuer that the config names, so a host that answers for another
issuer is refused (OIDC Discovery 1, section 4.3), and it must advertise the device endpoint this
CLI calls. A trailing slash and the case of the host are the only differences tolerated. No endpoint
is taken from the document: every endpoint is built from the configured issuer. The answer is not
followed across a redirect: the issuer's own host serves the document. The check sends no
credential and no proof.

The signal is the list runos_cli_sign_in. It counts only when it names both "local" and "code",
because the two ways ship together. A value that is not a list of strings fails the check, so a
document that the CLI can not read never leads to a link that holds a code.
*/
func CheckIssuer(issuer string, timeout time.Duration) (Discovery, error) {
	if err := config.ValidateIssuer(issuer); err != nil {
		return Discovery{}, fmt.Errorf("not checking the identity service: %w", err)
	}
	iss := config.CanonicalIssuer(issuer)
	c := api.NewClientWithTimeout(iss, timeout)
	c.HTTP().CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := c.Send(api.Request{Method: http.MethodGet, Path: DiscoveryPath})
	if err != nil {
		return Discovery{}, fmt.Errorf("could not reach %s: %w", iss, err)
	}
	if !res.OK() {
		return Discovery{}, fmt.Errorf("%s answered HTTP %d for its discovery document", iss, res.StatusCode)
	}
	var doc struct {
		Issuer         string    `json:"issuer"`
		DeviceEndpoint string    `json:"device_authorization_endpoint"`
		SignInWays     []*string `json:"runos_cli_sign_in"`
	}
	if err := res.Decode(&doc); err != nil {
		return Discovery{}, fmt.Errorf("%s did not answer a discovery document: %w", iss, err)
	}
	if config.CanonicalIssuer(doc.Issuer) != iss {
		return Discovery{}, fmt.Errorf("the discovery document at %s names issuer %q, not %q", iss, doc.Issuer, iss)
	}
	if doc.DeviceEndpoint != iss+"/device/authorize" {
		return Discovery{}, fmt.Errorf("the discovery document at %s does not offer the device sign-in endpoint (got %q)", iss, doc.DeviceEndpoint)
	}
	var ways []string
	for _, way := range doc.SignInWays {
		if way == nil {
			return Discovery{}, fmt.Errorf("the discovery document at %s has a null sign-in way", iss)
		}
		ways = append(ways, *way)
	}
	return Discovery{
		BrowserSignIn: slices.Contains(ways, "local") && slices.Contains(ways, "code"),
	}, nil
}
