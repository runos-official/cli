package dynacmd

import (
	"testing"

	"github.com/runos-official/cli/internal/auth"
)

func TestFormatAuthError(t *testing.T) {
	t.Parallel()
	t.Run("non-401 returns false", func(t *testing.T) {
		_, ok := formatAuthError(&APIError{StatusCode: 500, Body: []byte(`{"error":"boom"}`)}, auth.CredentialEnvKey)
		if ok {
			t.Error("expected false for non-401")
		}
	})
	t.Run("non-APIError returns false", func(t *testing.T) {
		_, ok := formatAuthError(errString("transport: connection refused"), auth.CredentialEnvKey)
		if ok {
			t.Error("expected false for non-APIError")
		}
	})
	t.Run("401 on an env-sourced secret warns that RUNOS_API_KEY overrides a fix", func(t *testing.T) {
		msg, ok := formatAuthError(&APIError{StatusCode: 401, Body: []byte(`{"error":"Invalid token"}`)}, auth.CredentialEnvKey)
		if !ok {
			t.Fatal("expected ok=true on 401")
		}
		for _, want := range []string{"authentication refused", "Invalid token", "RUNOS_API_KEY overrides", "RUNOS_API_URL"} {
			if !contains(msg, want) {
				t.Errorf("expected %q in formatted message, got:\n%s", want, msg)
			}
		}
		// Story 343 / FCR2030: conductor's 401 body carries no verified
		// credentialType, so the checklist must never claim this secret
		// is specifically a Personal Access Token. An Account API Key
		// hits this exact path and must get the same, type-neutral advice.
		if contains(msg, "PAT") {
			t.Errorf("a secret credential with no verified type must not be called a PAT, got:\n%s", msg)
		}
		// Finding 1107: must not name `account api-keys add/list` as THE
		// fix (those are legacy-only commands), only as one place a legacy
		// key's state can be checked.
		if contains(msg, "mint a new one via") {
			t.Errorf("must not prescribe a legacy-only command as the fix for an unverified-type credential, got:\n%s", msg)
		}
	})
	t.Run("401 on a stored secret points at login/logout, not the env var", func(t *testing.T) {
		msg, ok := formatAuthError(&APIError{StatusCode: 401, Body: []byte(`{"error":"Invalid token"}`)}, auth.CredentialStoredKey)
		if !ok {
			t.Fatal("expected ok=true on 401")
		}
		for _, want := range []string{"runos login --api-key", "runos logout", "RUNOS_API_URL"} {
			if !contains(msg, want) {
				t.Errorf("expected %q in formatted message, got:\n%s", want, msg)
			}
		}
		if contains(msg, "RUNOS_API_KEY overrides") {
			t.Errorf("a stored-secret refusal must not warn about the env var, which is a different source, got:\n%s", msg)
		}
		if contains(msg, "PAT") {
			t.Errorf("a secret credential with no verified type must not be called a PAT, got:\n%s", msg)
		}
	})
	/*
	 MEASURED ON A LIVE MACHINE, 2026-08-31. An operator on a browser sign-in, pointed at a conductor
	 that would not accept their token, was told to audit `RUNOS_API_KEY` and to run
	 `runos account api-keys list`. They had no secret credential. All three lines were about a
	 credential they were not using, and the one command that would have helped was not among them.
	*/
	t.Run("401 on a browser sign-in never mentions a secret credential", func(t *testing.T) {
		msg, ok := formatAuthError(&APIError{StatusCode: 401, Body: []byte(`{"error":"Invalid token"}`)}, auth.CredentialInteractive)
		if !ok {
			t.Fatal("expected ok=true on 401")
		}
		for _, unwanted := range []string{"RUNOS_API_KEY", "PAT", "api-keys"} {
			if contains(msg, unwanted) {
				t.Errorf("a browser sign-in must not be sent to audit %q, got:\n%s", unwanted, msg)
			}
		}
		if !contains(msg, "runos login") {
			t.Errorf("must name the one command that fixes it, got:\n%s", msg)
		}
		// Conductor's own words survive either way; they are what a diagnosis starts from.
		if !contains(msg, "Invalid token") {
			t.Errorf("must keep conductor's message, got:\n%s", msg)
		}
	})
	t.Run("401 with reason=revoked surfaces the timestamp distinctly", func(t *testing.T) {
		body := []byte(`{"error":"Invalid token","reason":"revoked","revokedAt":"2026-05-12T10:11:12Z"}`)
		msg, ok := formatAuthError(&APIError{StatusCode: 401, Body: body}, auth.CredentialEnvKey)
		if !ok {
			t.Fatal("expected ok=true on 401")
		}
		for _, want := range []string{"revoked at 2026-05-12T10:11:12Z"} {
			if !contains(msg, want) {
				t.Errorf("expected %q in formatted message, got:\n%s", want, msg)
			}
		}
	})
	// FCR 2724: conductor's auth middleware sends expiresAt.
	t.Run("401 with reason=expired surfaces the expiry conductor sends", func(t *testing.T) {
		body := []byte(`{"error":"Invalid token","reason":"expired","expiresAt":"2026-05-12T10:11:12Z"}`)
		msg, ok := formatAuthError(&APIError{StatusCode: 401, Body: body}, auth.CredentialEnvKey)
		if !ok || !contains(msg, "expired at 2026-05-12T10:11:12Z") {
			t.Errorf("ok=%v, message without the expiry:\n%s", ok, msg)
		}
	})
	t.Run("401 with reason=expired surfaces the timestamp distinctly", func(t *testing.T) {
		body := []byte(`{"error":"Invalid token","reason":"expired","expiredAt":"2026-05-12T10:11:12Z"}`)
		msg, ok := formatAuthError(&APIError{StatusCode: 401, Body: body}, auth.CredentialEnvKey)
		if !ok {
			t.Fatal("expected ok=true on 401")
		}
		for _, want := range []string{"expired at 2026-05-12T10:11:12Z"} {
			if !contains(msg, want) {
				t.Errorf("expected %q in formatted message, got:\n%s", want, msg)
			}
		}
	})
	t.Run("401 with unparseable body still gets hints", func(t *testing.T) {
		msg, ok := formatAuthError(&APIError{StatusCode: 401, Body: []byte(`not-json`)}, auth.CredentialEnvKey)
		if !ok {
			t.Fatal("expected ok=true on 401 even when body is not JSON")
		}
		if !contains(msg, "unauthorized") {
			t.Errorf("expected fallback message, got: %s", msg)
		}
	})
	// Story 427, panel 61 finding 4 / FPL573 ruling 2.3: a 401 with no
	// `reason` must never ASSERT revocation, rotation or expiry; it may
	// only name a human-sign-in route as a possibility.
	t.Run("401 with no reason does not assert revocation", func(t *testing.T) {
		for _, kind := range []auth.CredentialKind{auth.CredentialEnvKey, auth.CredentialStoredKey} {
			msg, ok := formatAuthError(&APIError{StatusCode: 401, Body: []byte(`{"error":"Invalid token"}`)}, kind)
			if !ok {
				t.Fatalf("%s: expected ok=true on 401", kind)
			}
			if contains(msg, "was it revoked, rotated or expired?") {
				t.Errorf("%s: a no-reason 401 must not assert revocation, got:\n%s", kind, msg)
			}
			if !contains(msg, "the server did not say why") || !contains(msg, "human sign-in") {
				t.Errorf("%s: expected the non-asserting hint, got:\n%s", kind, msg)
			}
		}
	})
	// A reason of "revoked" or "expired" is the server actually saying
	// so, so the assertion stays.
	t.Run("401 with reason=revoked still asserts revocation", func(t *testing.T) {
		msg, ok := formatAuthError(&APIError{StatusCode: 401, Body: []byte(`{"error":"Invalid token","reason":"revoked"}`)}, auth.CredentialEnvKey)
		if !ok {
			t.Fatal("expected ok=true on 401")
		}
		if !contains(msg, "was it revoked, rotated or expired?") {
			t.Errorf("expected the asserting hint when reason=revoked, got:\n%s", msg)
		}
	})
	// A newer conductor gives each refusal a code of its own (FCR 2720).
	t.Run("the code says why", func(t *testing.T) {
		const asserts, guesses = "was it revoked, rotated or expired?", "may need a human sign-in"
		for fields, want := range map[string]string{
			`"code":"auth.revoked"`:                                      asserts,
			`"code":"auth.expired"`:                                      asserts,
			`"code":"auth.invalid_credential"`:                           "First check it with another command",
			`"code":"auth.credential_required"`:                          "received no credential",
			`"code":"auth.invalid_credential","reason":"account_closed"`: "[account_closed]",
		} {
			for _, kind := range []auth.CredentialKind{auth.CredentialEnvKey, auth.CredentialStoredKey} {
				body := []byte(`{"error":"Invalid token",` + fields + `}`)
				msg, _ := formatAuthError(&APIError{StatusCode: 401, Body: body}, kind)
				if !contains(msg, want) || contains(msg, guesses) || contains(msg, "did not say why") {
					t.Errorf("%s, %s: want %q and no guess, got:\n%s", fields, kind, want, msg)
				}
			}
		}
	})
	// A body with no string "error" (a nested {code,reason} shape, or
	// an empty body) is neither of conductor's two known 401 shapes
	// (panel 61 finding 4 was not reproduced with manifest 49.107.1;
	// the sender of that 401 is unknown). It must not get the asserting
	// hint, and a nested code must still surface.
	t.Run("401 with a nested error object prints the nested code, not an assertion", func(t *testing.T) {
		body := []byte(`{"error":{"code":"gateway.denied","reason":"ignored"}}`)
		msg, ok := formatAuthError(&APIError{StatusCode: 401, Body: body}, auth.CredentialEnvKey)
		if !ok {
			t.Fatal("expected ok=true on 401")
		}
		if !contains(msg, "gateway.denied") {
			t.Errorf("expected the nested code to surface, got:\n%s", msg)
		}
		if contains(msg, "was it revoked, rotated or expired?") {
			t.Errorf("a nested-error body must not assert revocation, got:\n%s", msg)
		}
	})
	t.Run("401 with an empty body does not assert revocation", func(t *testing.T) {
		msg, ok := formatAuthError(&APIError{StatusCode: 401, Body: []byte(``)}, auth.CredentialStoredKey)
		if !ok {
			t.Fatal("expected ok=true on 401")
		}
		if !contains(msg, "unauthorized") {
			t.Errorf("expected the generic fallback message, got:\n%s", msg)
		}
		if contains(msg, "was it revoked, rotated or expired?") {
			t.Errorf("an empty body must not assert revocation, got:\n%s", msg)
		}
	})
}

func TestFormatDependentsError(t *testing.T) {
	t.Parallel()
	t.Run("non-409 returns false", func(t *testing.T) {
		_, ok := formatDependentsError(&APIError{StatusCode: 404, Body: []byte(`{"error":"nope"}`)})
		if ok {
			t.Error("expected false for non-409")
		}
	})
	t.Run("409 with no dependents returns false", func(t *testing.T) {
		body := []byte(`{"error":"some other 409"}`)
		_, ok := formatDependentsError(&APIError{StatusCode: 409, Body: body})
		if ok {
			t.Error("expected false when dependents list is missing")
		}
	})
	t.Run("409 with dependents formats nicely", func(t *testing.T) {
		body := []byte(`{
			"error": "service has dependents",
			"dependents": [
				{"type":"app","id":"abc12","name":"poll-app","alias":"poll-app-db"},
				{"type":"app","id":"def34","name":"auth-svc","alias":"auth-db"}
			]
		}`)
		msg, ok := formatDependentsError(&APIError{StatusCode: 409, Body: body})
		if !ok {
			t.Fatal("expected ok=true when dependents present")
		}
		for _, want := range []string{"service has dependents", "poll-app", "abc12", "poll-app-db", "auth-svc"} {
			if !contains(msg, want) {
				t.Errorf("expected %q in formatted message, got:\n%s", want, msg)
			}
		}
	})
	t.Run("non-APIError returns false", func(t *testing.T) {
		_, ok := formatDependentsError(errString("some other error"))
		if ok {
			t.Error("expected false for non-APIError")
		}
	})
}

// FPL31 D3 and criteria 13/14. A 403 from a module this account switched
// off has to name the module and the command that switches it on; every
// other 403 keeps the rendering it has today.
func TestFormatModuleNotEnabledError(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		err    error
		wantOk bool
	}{
		{
			name:   "the module gate names the enable command",
			err:    &APIError{StatusCode: 403, Body: []byte(`{"error":"Virtual Machines is not enabled","code":"module.not_enabled","module":"virt"}`)},
			wantOk: true,
		},
		{
			name: "a 403 with another code is left alone",
			err:  &APIError{StatusCode: 403, Body: []byte(`{"error":"Admin role required","code":"auth.role_required"}`)},
		},
		{
			name: "a 403 with no code is left alone",
			err:  &APIError{StatusCode: 403, Body: []byte(`{"error":"Forbidden"}`)},
		},
		{
			name: "the code without a module names nothing, so it is left alone",
			err:  &APIError{StatusCode: 403, Body: []byte(`{"error":"nope","code":"module.not_enabled"}`)},
		},
		{
			name: "the code on another status is left alone",
			err:  &APIError{StatusCode: 404, Body: []byte(`{"error":"nope","code":"module.not_enabled","module":"virt"}`)},
		},
		{
			name: "a body that is not JSON is left alone",
			err:  &APIError{StatusCode: 403, Body: []byte(`<html>403</html>`)},
		},
		{
			name: "a transport error is not an APIError",
			err:  errString("dial tcp: connection refused"),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			msg, ok := formatModuleNotEnabledError(tc.err)
			if ok != tc.wantOk {
				t.Fatalf("ok = %v, want %v (msg %q)", ok, tc.wantOk, msg)
			}
			if !tc.wantOk {
				return
			}
			// The command is the whole point of the line.
			if !contains(msg, "runos account modules enable virt") {
				t.Errorf("the line does not name the command that fixes it: %s", msg)
			}
			// One line: this is rendered beside cobra's "Error: " prefix.
			if contains(msg, "\n") {
				t.Errorf("the refusal must be one line, got:\n%s", msg)
			}
			for _, want := range []string{"virt", "403", "module.not_enabled"} {
				if !contains(msg, want) {
					t.Errorf("the line omits %q: %s", want, msg)
				}
			}
		})
	}
}
