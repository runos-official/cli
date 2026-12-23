package cmd

import (
	"fmt"
	"time"
)

/*
The "Expires:" line of the text Session block.

A secret credential is never verified here, so the line makes a claim about local storage only
(finding 1109). For a browser sign-in, conductor stamps the session end on the profile probe, and
the line prints that end (FCR 1578). The header is absent when conductor applies no bound, and only
then does the line say "Never".
*/
func statusExpiresLine(method authMethod, sessionExpiresAt string) string {
	if method == authEnvKey {
		return "not tracked locally (the CLI does not verify the credential's validity; run 'unset RUNOS_API_KEY' to stop using it)"
	}
	if isSecretMethod(method) {
		return "not tracked locally (the CLI does not verify a stored credential's validity; run 'runos logout' to clear it)"
	}
	if sessionExpiresAt != "" {
		if at, err := time.Parse(time.RFC3339, sessionExpiresAt); err == nil {
			return fmt.Sprintf("%s (run 'runos login' to sign in again)", at.Local().Format("2006-01-02 15:04:05"))
		}
	}
	return "Never (run 'runos logout' to sign out)"
}
