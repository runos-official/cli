package apps

import "strings"

// RedactSecrets walks a DiffReport in place and replaces any sensitive
// content (secret-env unified diff values, secret-file unified diffs)
// with redaction markers. Plain env values are committed to VCS by
// definition and stay readable.
//
// Used by the deploy drift gate (I4-B): the gate's purpose is to show
// what's about to change, not to surface credentials. Pre-fix, deploy
// printed `DATABASE_URL=postgresql://user:pass@host/db` straight to
// the terminal, which CI logs persist verbatim. The values aren't
// useful for the deploy decision (the user already authored them in
// `.secret.env`), so always-redacting in the gate is the safer
// default. Mirrors the redaction `apps_diff` opts in to via
// `--redact-secrets`.
func (r *DiffReport) RedactSecrets() {
	if r == nil {
		return
	}
	if r.SecretEnv.UnifiedDiff != "" {
		r.SecretEnv.UnifiedDiff = RedactEnvUnifiedDiff(r.SecretEnv.UnifiedDiff)
	}
	for i := range r.SecretFiles.Entries {
		r.SecretFiles.Entries[i].UnifiedDiff = ""
	}
}

// RedactEnvUnifiedDiff replaces values in a `KEY=VALUE`-style unified
// diff with `<redacted>` markers, preserving line markers (+/-/space)
// and diff headers. Used when the diff is being emitted into a context
// where env values are sensitive — most importantly the MCP tool path,
// where output flows into an LLM's context and may be persisted.
//
// Lines that don't look like env entries (diff hunks, headers, blank
// lines) pass through unchanged.
func RedactEnvUnifiedDiff(diff string) string {
	if diff == "" {
		return ""
	}
	var b strings.Builder
	lines := strings.Split(diff, "\n")
	for i, line := range lines {
		if len(line) > 0 {
			marker := line[0]
			if marker == '+' || marker == '-' || marker == ' ' {
				body := line[1:]
				// Skip the unified-diff file headers ("--- local", "+++ server").
				if !(strings.HasPrefix(body, "--") || strings.HasPrefix(body, "++")) {
					if eq := strings.Index(body, "="); eq >= 0 {
						b.WriteByte(marker)
						b.WriteString(body[:eq])
						b.WriteString("=<redacted>")
						if i < len(lines)-1 {
							b.WriteByte('\n')
						}
						continue
					}
				}
			}
		}
		b.WriteString(line)
		if i < len(lines)-1 {
			b.WriteByte('\n')
		}
	}
	return b.String()
}
