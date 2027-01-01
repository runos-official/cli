package cmd

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/runos-official/cli/internal/api"
	"github.com/runos-official/cli/internal/config"
)

/*
What CONDUCTOR says about the current sign-in, which is a different question from whether the
identity service will still give a token. Conductor has its own bound on a session, so status asks it.

UNREACHABLE IS NOT EXPIRED. A laptop on a train must not be told its session has ended: that would
send someone through a browser sign-in to fix a problem they do not have. `known` is false for
anything other than a clear answer, and the caller keeps what it already believed.
*/
type sessionProbe struct {
	accepted  bool
	expiresAt time.Time
	message   string
	profile   *accountProfile
	/*
	 Whether the refusal was specifically a sign-in that AGED OUT, as opposed to a credential
	 conductor will not take for some other reason.

	 The two need telling apart because they are different situations with the same remedy, and a
	 flag named `sessionExpired` must not be set for a token that was refused as invalid. Both still send the person to `runos login`, which is why the distinction is easy to
	 lose and worth keeping.
	*/
	expired bool
}

func probeSessionWithToken(cfg *config.Config, token string) (sessionProbe, bool, error) {
	return probeSessionContext(context.Background(), cfg, token)
}

// probeSessionContext is probeSessionWithToken that ends with ctx.
func probeSessionContext(ctx context.Context, cfg *config.Config, token string) (sessionProbe, bool, error) {
	aid, baseURL := cfg.GetAccountID(), cfg.GetAPIURL()
	if aid == "" || baseURL == "" {
		return sessionProbe{}, false, nil
	}
	result, err := api.NewClient(baseURL).SendContext(ctx, api.Request{
		Method: http.MethodGet, Path: "/" + url.PathEscape(aid) + "/account/profile", Token: token,
	})
	if err != nil {
		// Unreachable is not expired, but the version gate is a refusal of this CLI, not a network fact.
		return sessionProbe{}, false, gateOf(err)
	}
	accepted, known := sessionProbeVerdict(result.StatusCode)
	if !known {
		return sessionProbe{}, false, nil
	}
	if !accepted {
		expired := result.SessionExpired()
		message := result.ErrorMessage()
		if !expired {
			message = refusedCredentialMessage(message, baseURL)
		}
		return sessionProbe{accepted: false, message: message, expired: expired}, true, nil
	}
	probe := sessionProbe{accepted: true, expiresAt: result.SessionExpiresAt()}
	var profile accountProfile
	if result.Decode(&profile) == nil {
		probe.profile = &profile
	}
	return probe, true, nil
}

func applySessionProbe(status map[string]any, probe sessionProbe, known bool) {
	if !known {
		return
	}
	if !probe.accepted {
		status["authenticated"] = false
		status["authError"] = probe.message
		if probe.expired {
			status["sessionExpired"] = true
		}
	} else if !probe.expiresAt.IsZero() {
		status["sessionExpiresAt"] = probe.expiresAt.UTC().Format(time.RFC3339)
	}
}

/*
Whether conductor accepts this credential, decided from the status code alone.

MEASURED 2026-08-31. This used to report a refusal ONLY for `auth.session_expired` and call every
other 401 "nothing learned", which produced a machine where `runos clusters list` answered
`authentication refused (401): Invalid token` and `runos status` answered `Authentication: ✓ Logged
in`, seconds apart, from one credential.

A 401 IS something learned: the credential is refused. 403 and 5xx are not. A 403 means the
credential was ACCEPTED and this one action is not allowed, and calling that a sign-out would send
somebody to a browser to fix a permission.

It takes the STATUS AND NOTHING ELSE. It used to accept conductor's error code as well and never
read it, which reads as "the code changes the verdict" to anyone extending this. It does not: the
code says WHY the credential was refused, which the caller uses to pick the sentence, and a refusal
is a refusal whatever the reason.

Pure, so the table above can cover every case without a conductor.
*/
func sessionProbeVerdict(statusCode int) (accepted, known bool) {
	switch {
	case statusCode == http.StatusUnauthorized:
		return false, true
	case statusCode >= 200 && statusCode < 300:
		return true, true
	default:
		return false, false
	}
}

/*
What to say when conductor refuses the credential but did not say the session aged out.

"Your session has expired" would be a guess. The token may belong to another environment, or be
wrong in a way nobody here can name. What is certain is that conductor will
not take it and that signing in again is the thing to try, so the sentence says exactly that and
keeps conductor's own words for whoever is diagnosing it.
*/
func refusedCredentialMessage(conductorMessage, apiURL string) string {
	detail := strings.TrimSpace(conductorMessage)
	if detail == "" {
		detail = "the credential was refused"
	}
	where := strings.TrimSpace(apiURL)
	if where == "" {
		return fmt.Sprintf("RunOS refused this sign-in (%s). Run 'runos login' to sign in again.", detail)
	}
	// NAMING THE ENVIRONMENT is the useful half, and the reason this sentence exists.
	//
	// Measured 2026-08-31: an operator was signed in, genuinely, and had switched the CLI to a
	// different environment. Their credential belonged to the environment they came from, so every
	// request was refused while they were quite correct that they had signed in. "RunOS refused
	// this sign-in" on its own invites the answer "no I did not, I am signed in", which is what
	// happened. The address says which RunOS is refusing, and therefore which one to sign in to.
	return fmt.Sprintf(
		"%s refused this sign-in (%s). You may be signed in to a different environment; run 'runos login' to sign in to this one.",
		where, detail,
	)
}
