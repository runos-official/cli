package dynacmd

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/runos-official/cli/internal/auth"
)

// humanOnlyAPIKeyMessage is conductor's exact sentence for a route every
// API key (and every PAT; same code path) is refused on, whether or not
// the credential itself is valid (src/api/middleware/auth.ts,
// denyApiKey). An older conductor sends this sentence with no code, so
// for that one the match is on this exact string. Delete it, and the
// fallback in humanOnlyAPIKeyRefusal, when no such conductor is live.
const humanOnlyAPIKeyMessage = "Forbidden: API keys cannot perform this action"

// humanSignInRequiredCode is what a newer conductor sends with that
// refusal (FCR 2720). The code decides, and the sentence is free to
// change.
const humanSignInRequiredCode = "auth.human_sign_in_required"

// securityKeyRequiredReason is the value Roid's typed-credential create
// routes send when an account's own policy requires a registered
// security key and the caller holds none: 403, code authz.needs
// (objective plan FPL403 ruling R7-8; operator addendum 169). That
// policy is OPTIONAL and off by default, so no CLI help states the
// requirement. Review finding 1556: the repo's own already-shipped decoders for this exact Roid refusal
// (internal/roidapi/refusal.go:147,
// internal/kubeaccess/refusal.go:108-117/token.go:117) all put the
// discriminator in `requirement`, not `reason`; securityKeyRequired
// checks both field names, flat and nested under "error", since
// conductor relays Roid's typed-credential refusals as-is and this repo
// has no confirmed live sample of this exact route's wire shape.
const securityKeyRequiredReason = "security_key_required"

// consoleSecurityKeyRefusal is the R7-8 refusal sentence (R7-8 replaces
// R7-6 after operator addendum 169): byte-identical across Console and
// the CLI. It names the ACCOUNT's policy, because a security key is not
// a platform requirement for creating a machine key; only an account
// whose administrator switched the policy on ever sends this refusal.
const consoleSecurityKeyRefusal = "This account requires a registered security key for this action. Add a security key on your MFA page, then try again."

// formatRefusalHint renders a 403 the CLI's own surface can explain
// better than conductor's bare sentence: a route an account's own
// policy closes until the caller registers a security key (ruling
// R7-8), or a route closed to every secret credential regardless of
// validity (FCR 2720). (_, false) when neither shape matches, so the
// caller keeps the default rendering.
func formatRefusalHint(err error, credential auth.CredentialKind) (string, bool) {
	apiErr, ok := err.(*APIError)
	if !ok || apiErr.StatusCode != http.StatusForbidden {
		return "", false
	}
	if securityKeyRequired(apiErr.Body) {
		return consoleSecurityKeyRefusal, true
	}
	if sentence, ok := humanOnlyAPIKeyRefusal(apiErr.Body); ok && credential.IsSecretCredential() {
		return sentence + "\nThis command needs a human sign-in (`runos login`). The credential itself was not judged.", true
	}
	return "", false
}

// applyRefusalHint is the one gate executor.Execute calls: rewritten
// only for a person (review finding 1555). Under --json the envelope
// must keep the typed *APIError so BuildAPIErrorEnvelope can forward
// `code`/`reason` (or `requirement`) to a machine consumer; conductor's
// bare sentence is what a script branches on, not this CLI's prose.
func applyRefusalHint(err error, credential auth.CredentialKind, jsonOutput bool) error {
	if jsonOutput {
		return err
	}
	if msg, ok := formatRefusalHint(err, credential); ok {
		return fmt.Errorf("%s", msg)
	}
	return err
}

func securityKeyRequired(body []byte) bool {
	var flat struct {
		Reason      string `json:"reason"`
		Requirement string `json:"requirement"`
	}
	_ = json.Unmarshal(body, &flat)
	if flat.Reason == securityKeyRequiredReason || flat.Requirement == securityKeyRequiredReason {
		return true
	}
	var nested struct {
		Error struct {
			Reason      string `json:"reason"`
			Requirement string `json:"requirement"`
		} `json:"error"`
	}
	_ = json.Unmarshal(body, &nested)
	return nested.Error.Reason == securityKeyRequiredReason || nested.Error.Requirement == securityKeyRequiredReason
}

// humanOnlyAPIKeyRefusal returns the server's own sentence when body
// refuses the route to every API key.
func humanOnlyAPIKeyRefusal(body []byte) (string, bool) {
	var flat struct {
		Error string `json:"error"`
		Code  string `json:"code"`
	}
	_ = json.Unmarshal(body, &flat)
	if flat.Code == humanSignInRequiredCode {
		return cmp.Or(flat.Error, humanOnlyAPIKeyMessage), true
	}
	return humanOnlyAPIKeyMessage, flat.Code == "" && flat.Error == humanOnlyAPIKeyMessage
}
