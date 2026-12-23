package cmd

import (
	"strings"
	"testing"
	"time"
)

func TestStatusExpiresLine(t *testing.T) {
	known := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name      string
		method    authMethod
		expiresAt string
		want      string
		notWant   string
	}{
		{name: "a browser session with a known end prints the end", method: authFirebase,
			expiresAt: known.Format(time.RFC3339), want: known.Local().Format("2006-01-02 15:04:05"), notWant: "Never"},
		{name: "a browser session with no bound says Never", method: authFirebase, want: "Never"},
		{name: "an unparseable end is not printed as a time", method: authFirebase, expiresAt: "soon", want: "Never"},
		{name: "a stored secret makes no claim about the server", method: authStoredKey,
			expiresAt: known.Format(time.RFC3339), want: "not tracked locally", notWant: "Never"},
		{name: "an env secret makes no claim about the server", method: authEnvKey, want: "not tracked locally"},
		{name: "logout clears a stored secret", method: authStoredKey, want: "runos logout"},
		{name: "logout does not clear an env secret", method: authEnvKey, want: "unset RUNOS_API_KEY", notWant: "logout"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := statusExpiresLine(tc.method, tc.expiresAt)
			if !strings.Contains(got, tc.want) {
				t.Errorf("statusExpiresLine = %q, want it to contain %q", got, tc.want)
			}
			if tc.notWant != "" && strings.Contains(got, tc.notWant) {
				t.Errorf("statusExpiresLine = %q, must not contain %q", got, tc.notWant)
			}
		})
	}
}
