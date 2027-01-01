package cmd

import (
	"errors"
	"fmt"
	"time"

	"github.com/runos-official/cli/internal/config"
	"github.com/runos-official/cli/internal/roidauth"
)

// issuerCheckTimeout bounds the discovery check, so a dead issuer costs a sign-in a few seconds
// and no more.
const issuerCheckTimeout = 5 * time.Second

// discoverIssuer is the discovery request itself. A var so a test sees the timeout it is given.
var discoverIssuer = roidauth.CheckIssuer

// checkRoidIssuer asks the issuer for a valid discovery document. A var so tests stub it.
var checkRoidIssuer = func(issuer string) (roidauth.Discovery, error) {
	return discoverIssuer(issuer, issuerCheckTimeout)
}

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
checkSignInService decides whether a sign-in can start, and returns what the issuer announces. The
caller has run the issuer refresh and the environment consistency gate first.

Every browser sign-in asks the issuer for its discovery document first, also when this machine
already holds a sign-in. The answer decides which address the person gets. So a failed read stops
the sign-in and names the issuer: a guess could show a link that holds a code. A recorded sign-in
is not changed by a failure. There is no other way to sign in, so nothing falls back.
*/
func checkSignInService(cfg *config.Config, report signInReporter) (roidauth.Discovery, error) {
	if cfg.AuthIssuer == "" {
		report.Failed("identity_service_unknown", errNoSignInService.Error())
		return roidauth.Discovery{}, errNoSignInService
	}
	found, err := checkRoidIssuer(cfg.AuthIssuer)
	if err != nil {
		failure := fmt.Errorf("could not check the RunOS identity service at %s: %w.\nTry again later", config.CanonicalIssuer(cfg.AuthIssuer), err)
		report.Failed("identity_service_unavailable", failure.Error())
		return roidauth.Discovery{}, failure
	}
	return found, nil
}
