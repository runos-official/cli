package vpn

import (
	"regexp"
	"strings"
)

/*
redactText removes anything credential-shaped from a string before it is written to a log, a trace
or a report.

THE RULE IS "NEVER WRITE IT", and this is the second line of defence, not the first: the daemon's
log lines are built from ids and error text, and none of them is given a token or a key. This exists
because error text is not under our control. An HTTP client error can carry a signed URL, an engine
error can echo a configuration line, and a report is pasted into a chat. Over-redaction costs a few
characters of a line; one leaked session token costs an incident.

What it does NOT touch: account, device and cluster ids, hostnames and addresses. They identify a
report, `vpn status` already prints them, and none of them is a credential.
*/

var (
	// A signed URL carries its credential in the query string.
	urlQueryPattern = regexp.MustCompile(`(https?://[^\s?"']+)\?[^\s"']+`)
	// user:password@ (or a bare token@) in front of the host of any URL.
	urlUserinfoPattern = regexp.MustCompile(`([A-Za-z][A-Za-z0-9+.-]*://)[^\s/@"']+@`)
	// Bearer and Basic carry the credential in the word after the scheme.
	authSchemePattern = regexp.MustCompile(`(?i)\b((?:bearer|basic)\s+)\S+`)
	jwtPattern        = regexp.MustCompile(`eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]*`)
	// A field NAMED like a secret, in `name: value`, `name=value` or JSON form. The api key family
	// has no word boundary on purpose: RUNOS_API_KEY and X-Api-Key both end in the name.
	namedSecretPattern = regexp.MustCompile(
		`(?i)(token|secret|psk|private[_-]?key|preshared[_-]?key|password|passphrase|authorization|` +
			`api[_-]?key|access[_-]?key|credential|signature)(["']?\s*[:=]\s*["']?)([^\s"',}&]+)`)
	// A secret word followed by its value with no separator: `session token abcdef123456`. The value
	// must look like one (long, with a digit), so `token refresh failed` is left alone.
	bareSecretPattern = regexp.MustCompile(
		`(?i)((?:token|secret|password|passphrase|pass|api[ _-]?key|key|pat)s?\s+)([A-Za-z0-9._~+/=-]{12,})`)
	// A WireGuard key in base64 is 32 bytes: 43 characters and one padding sign.
	base64KeyPattern = regexp.MustCompile(`[A-Za-z0-9+/]{43}=`)
	// The same key in the hex form the engine's configuration interface uses.
	hexKeyPattern = regexp.MustCompile(`\b[0-9a-fA-F]{64}\b`)
	// A cookie header carries its session in the value, whatever the cookie is called.
	cookiePattern = regexp.MustCompile(`(?i)\b((?:set-)?cookie\s*:\s*)[^\r\n]+`)
	// A PEM private key, through its end line, or to the end of the text when the end was cut off.
	pemKeyPattern = regexp.MustCompile(`(?s)-----BEGIN [A-Z ]*PRIVATE KEY-----.*?(?:-----END [A-Z ]*PRIVATE KEY-----|$)`)
	// A long path segment of a URL is a token (a download or template link carries its credential
	// in the path, not the query).
	urlPathTokenPattern = regexp.MustCompile(`(://[^\s/"']+(?:/[^\s/?#"']*)*?/)([A-Za-z0-9_-]{24,})`)
	// A long opaque run of letters and digits that follows nothing recognisable: an API key or a
	// token printed bare. WireGuard keys, UUIDs and hostnames do not match (see looksLikeSecret).
	opaqueTokenPattern = regexp.MustCompile(`[A-Za-z0-9_-]{32,}`)
	uuidPattern        = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	// A whole RunOS/Roid bearer secret, prefix and public id included, matched and masked as ONE
	// unit before opaqueTokenPattern above would otherwise mask only the trailing secret and leave
	// a prefix and id visible in the report. Ported from Roid's own authoritative definition
	// (roid/internal/secretshape/secretshape.go, commit da5fdcbd97c4) rather than re-derived, so
	// this and internal/dynacmd's credential-response guard never drift from the producer:
	//   - typed:  runos_(pat|key)_<canonical lowercase uuid>.<43-char unpadded base64url> (FPL411).
	//   - legacy: runos_pat_<10-char unambiguous>.<32-char unambiguous> (Conductor apiKeys.ts).
	//   - notify: runos_ntk_<10-char unambiguous>.<32-char unambiguous>, 53 characters total
	//     (handbook article 220, create-notify-key). Review finding 1150.
	//   - vpn:    runos_vpn_<session id>.<32-char unambiguous> (Conductor vpn/sessionToken.ts).
	//   - roid:   rk_<43-char unpadded base64url> (Roid's own legacy personal-key secret, still
	//     minted by personalkeys.go/accounts.go). Roid's other short-prefixed internal bearer
	//     shapes (at_, rt_, mcp_, ...) are deliberately not ported: see the long comment on
	//     runosSecretPattern in internal/dynacmd/credential_output.go for why (they false-positive
	//     inside ordinary long identifiers) and why rk_ alone is kept.
	// No trailing \b: a base64url secret can end in `-`/`_`, which is not a boundary in Go's RE2,
	// and missing it there would be a false negative (see the mirror comment in
	// internal/dynacmd/credential_output.go).
	runosCredentialPattern = regexp.MustCompile(
		`runos_(?:pat|key)_[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\.[A-Za-z0-9_-]{43}` +
			`|runos_pat_[ABCDEFGHJKLMNPQRSTUVWXYZabcdefghjkmnpqrstuvwxyz23456789]{10}\.[ABCDEFGHJKLMNPQRSTUVWXYZabcdefghjkmnpqrstuvwxyz23456789]{32}` +
			`|runos_ntk_[ABCDEFGHJKLMNPQRSTUVWXYZabcdefghjkmnpqrstuvwxyz23456789]{10}\.[ABCDEFGHJKLMNPQRSTUVWXYZabcdefghjkmnpqrstuvwxyz23456789]{32}` +
			`|runos_vpn_[a-z0-9]+\.[ABCDEFGHJKLMNPQRSTUVWXYZabcdefghjkmnpqrstuvwxyz23456789]{32}` +
			`|rk_[A-Za-z0-9_-]{43}`,
	)
)

const redacted = "<redacted>"

func redactText(s string) string {
	s = runosCredentialPattern.ReplaceAllString(s, redacted)
	s = urlQueryPattern.ReplaceAllString(s, "${1}?"+redacted)
	s = urlUserinfoPattern.ReplaceAllString(s, "${1}"+redacted+"@")
	s = authSchemePattern.ReplaceAllString(s, "${1}"+redacted)
	s = jwtPattern.ReplaceAllString(s, redacted)
	s = namedSecretPattern.ReplaceAllString(s, "${1}${2}"+redacted)
	s = bareSecretPattern.ReplaceAllStringFunc(s, redactBareSecret)
	s = cookiePattern.ReplaceAllString(s, "${1}"+redacted)
	s = pemKeyPattern.ReplaceAllString(s, redacted)
	s = urlPathTokenPattern.ReplaceAllStringFunc(s, redactPathToken)
	s = base64KeyPattern.ReplaceAllString(s, redacted)
	s = hexKeyPattern.ReplaceAllString(s, redacted)
	s = opaqueTokenPattern.ReplaceAllStringFunc(s, redactOpaque)
	return s
}

// looksLikeSecret says whether a long run reads as a credential: letters AND digits, and not a UUID
// (device and account ids are UUID-shaped, and a report needs them).
func looksLikeSecret(run string) bool {
	if uuidPattern.MatchString(run) || strings.Contains(run, redacted) {
		return false
	}
	return strings.ContainsAny(run, "0123456789") && strings.ContainsAny(run, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ")
}

func redactOpaque(run string) string {
	if looksLikeSecret(run) {
		return redacted
	}
	return run
}

// redactPathToken masks the long last segment a urlPathTokenPattern match ends in.
func redactPathToken(match string) string {
	m := urlPathTokenPattern.FindStringSubmatch(match)
	if m == nil || !looksLikeSecret(m[2]) {
		return match
	}
	return m[1] + redacted
}

// redactBareSecret masks the value of a bareSecretPattern match when it contains a digit.
func redactBareSecret(match string) string {
	m := bareSecretPattern.FindStringSubmatch(match)
	if m == nil || !strings.ContainsAny(m[2], "0123456789") || uuidPattern.MatchString(m[2]) {
		return match
	}
	return m[1] + redacted
}
