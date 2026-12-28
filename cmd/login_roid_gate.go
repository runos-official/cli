package cmd

import (
	"errors"
	"fmt"
	"time"

	"github.com/runos-official/cli/internal/config"
	"github.com/runos-official/cli/internal/roidauth"
)

// issuerCheckTimeout bounds the discovery check, so a dead issuer costs a new sign-in a few
// seconds and no more.
const issuerCheckTimeout = 5 * time.Second

// discoverIssuer is the discovery request itself. A var so a test sees the timeout it is given.
var discoverIssuer = roidauth.CheckIssuer

// checkRoidIssuer asks the issuer for a valid discovery document. A var so tests stub it.
var checkRoidIssuer = func(issuer string) error { return discoverIssuer(issuer, issuerCheckTimeout) }

// signInNoticer is a reporter that can carry a notice that is not a failure. Only the JSON stream
// does: RunOS Desktop keeps the CLI's stderr aside and shows it only when the command fails, so a
// notice written there alone is never seen on a sign-in that succeeds.
type signInNoticer interface{ Notice(reason, message string) }

// errNoSignInService is the answer for a profile with no issuer. A published environment names its
// issuer, and the refresh before this check fills it. So the profile is a custom one, or the refresh
// could not read the environments.
var errNoSignInService = errors.New("the CLI does not know the sign-in service of this environment. Check your connection and run 'runos login' again.\n" +
	"For an environment of your own, name its issuer first: runos config set auth-issuer <issuer-url>")

/*
checkSignInService decides whether a sign-in can start. The caller has run the issuer refresh and the
environment consistency gate first.

A NEW sign-in first asks the issuer for its discovery document, so a person is not sent to a sign-in
that cannot finish. Any failure stops the sign-in and names the issuer. There is no other way to sign
in, so nothing falls back.

The check applies only where this machine holds no roid sign-in for the issuer. An established one
goes on, and fails where the person can see it.
*/
func checkSignInService(cfg *config.Config, report signInReporter) error {
	if cfg.AuthIssuer == "" {
		report.Failed("identity_service_unknown", errNoSignInService.Error())
		return errNoSignInService
	}
	if cfg.HasRoidSignIn() {
		return nil
	}
	if err := checkRoidIssuer(cfg.AuthIssuer); err != nil {
		failure := fmt.Errorf("could not check the RunOS identity service at %s: %w.\nTry again later", config.CanonicalIssuer(cfg.AuthIssuer), err)
		report.Failed("identity_service_unavailable", failure.Error())
		return failure
	}
	return nil
}
