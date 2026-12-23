package dynacmd

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/runos-official/cli/internal/auth"
	"github.com/runos-official/cli/internal/manifest"
)

// Ruling R7-8 (objective plan FPL403, replacing R7-6 after operator
// addendum 169): Console and the CLI land the same bytes, and the
// sentence names the ACCOUNT's own policy rather than a platform
// requirement, because a security key is optional and off by default.
func TestConsoleSecurityKeyRefusalMatchesRulingR78(t *testing.T) {
	const ruling = "This account requires a registered security key for this action. Add a security key on your MFA page, then try again."
	if consoleSecurityKeyRefusal != ruling {
		t.Fatalf("consoleSecurityKeyRefusal = %q, want the R7-8 ruling text %q", consoleSecurityKeyRefusal, ruling)
	}
}

func TestFormatRefusalHint(t *testing.T) {
	t.Parallel()
	t.Run("non-403 returns false", func(t *testing.T) {
		_, ok := formatRefusalHint(&APIError{StatusCode: 401, Body: []byte(`{"error":"Invalid token"}`)}, auth.CredentialEnvKey)
		if ok {
			t.Error("expected false for non-403")
		}
	})
	t.Run("non-APIError returns false", func(t *testing.T) {
		_, ok := formatRefusalHint(errString("transport: connection refused"), auth.CredentialEnvKey)
		if ok {
			t.Error("expected false for non-APIError")
		}
	})
	// T8: ruling R7-8. Conductor relays Roid's typed-credential 403 as-is,
	// so both the flat and the Roid-native nested shape must be recognised.
	t.Run("flat reason security_key_required prints the R7-8 sentence", func(t *testing.T) {
		body := []byte(`{"error":"Forbidden","code":"authz.needs","reason":"security_key_required"}`)
		msg, ok := formatRefusalHint(&APIError{StatusCode: 403, Body: body}, auth.CredentialRoid)
		if !ok {
			t.Fatal("expected ok=true")
		}
		if msg != consoleSecurityKeyRefusal {
			t.Errorf("msg = %q, want %q", msg, consoleSecurityKeyRefusal)
		}
	})
	t.Run("nested error.reason security_key_required prints the same sentence", func(t *testing.T) {
		body := []byte(`{"error":{"code":"authz.needs","reason":"security_key_required"}}`)
		msg, ok := formatRefusalHint(&APIError{StatusCode: 403, Body: body}, auth.CredentialRoid)
		if !ok {
			t.Fatal("expected ok=true")
		}
		if msg != consoleSecurityKeyRefusal {
			t.Errorf("msg = %q, want %q", msg, consoleSecurityKeyRefusal)
		}
	})
	// Review finding 1556: the repo's own already-shipped decoders for
	// this Roid refusal (internal/roidapi/refusal.go,
	// internal/kubeaccess/refusal.go) put the discriminator in
	// `requirement`, not `reason`. Both field names must work, flat and
	// nested, since this repo has no confirmed live sample of this
	// exact route's wire shape.
	t.Run("flat requirement security_key_required prints the R7-8 sentence", func(t *testing.T) {
		body := []byte(`{"error":"Forbidden","code":"authz.needs","requirement":"security_key_required"}`)
		msg, ok := formatRefusalHint(&APIError{StatusCode: 403, Body: body}, auth.CredentialRoid)
		if !ok {
			t.Fatal("expected ok=true")
		}
		if msg != consoleSecurityKeyRefusal {
			t.Errorf("msg = %q, want %q", msg, consoleSecurityKeyRefusal)
		}
	})
	t.Run("nested error.requirement security_key_required prints the same sentence", func(t *testing.T) {
		body := []byte(`{"error":{"code":"authz.needs","requirement":"security_key_required"}}`)
		msg, ok := formatRefusalHint(&APIError{StatusCode: 403, Body: body}, auth.CredentialRoid)
		if !ok {
			t.Fatal("expected ok=true")
		}
		if msg != consoleSecurityKeyRefusal {
			t.Errorf("msg = %q, want %q", msg, consoleSecurityKeyRefusal)
		}
	})
	t.Run("security_key_required applies for a secret credential too", func(t *testing.T) {
		body := []byte(`{"error":"Forbidden","code":"authz.needs","reason":"security_key_required"}`)
		_, ok := formatRefusalHint(&APIError{StatusCode: 403, Body: body}, auth.CredentialEnvKey)
		if !ok {
			t.Fatal("expected ok=true")
		}
	})
	// T7: FCR 2720. The sentence match is pinned to conductor's exact
	// string so a wording change there fails this test.
	t.Run("human-only refusal for a secret credential adds the sign-in line", func(t *testing.T) {
		body := []byte(`{"error":"Forbidden: API keys cannot perform this action"}`)
		for _, kind := range []auth.CredentialKind{auth.CredentialEnvKey, auth.CredentialStoredKey} {
			msg, ok := formatRefusalHint(&APIError{StatusCode: 403, Body: body}, kind)
			if !ok {
				t.Fatalf("%s: expected ok=true", kind)
			}
			if !contains(msg, humanOnlyAPIKeyMessage) {
				t.Errorf("%s: expected conductor's own sentence to survive, got:\n%s", kind, msg)
			}
			if !contains(msg, "human sign-in") || !contains(msg, "runos login") {
				t.Errorf("%s: expected the human-sign-in line, got:\n%s", kind, msg)
			}
		}
	})
	// The code decides, so conductor can change its sentence (FCR 2720).
	t.Run("the code makes it a human-only refusal, whatever the sentence", func(t *testing.T) {
		const sentence = "Forbidden: this needs a person"
		body := []byte(`{"error":"` + sentence + `","code":"auth.human_sign_in_required"}`)
		msg, ok := formatRefusalHint(&APIError{StatusCode: 403, Body: body}, auth.CredentialEnvKey)
		if !ok || !contains(msg, sentence) || !contains(msg, "human sign-in") || contains(msg, "API keys") {
			t.Errorf("ok=%v, want the server's sentence and the sign-in line, got:\n%s", ok, msg)
		}
		if msg, ok := formatRefusalHint(&APIError{StatusCode: 403, Body: body}, auth.CredentialInteractive); ok {
			t.Errorf("an older sign-in keeps the server's own sentence, got:\n%s", msg)
		}
	})
	t.Run("another code wins over the sentence", func(t *testing.T) {
		body := []byte(`{"error":"Forbidden: API keys cannot perform this action","code":"authz.denied"}`)
		if msg, ok := formatRefusalHint(&APIError{StatusCode: 403, Body: body}, auth.CredentialEnvKey); ok {
			t.Errorf("want false, got:\n%s", msg)
		}
	})
	t.Run("human-only refusal for a non-secret credential is left alone", func(t *testing.T) {
		body := []byte(`{"error":"Forbidden: API keys cannot perform this action"}`)
		_, ok := formatRefusalHint(&APIError{StatusCode: 403, Body: body}, auth.CredentialRoid)
		if ok {
			t.Error("a human sign-in is not refused by this message; expected false")
		}
	})
	t.Run("an unrelated 403 is left alone", func(t *testing.T) {
		_, ok := formatRefusalHint(&APIError{StatusCode: 403, Body: []byte(`{"error":"Forbidden: admin role required"}`)}, auth.CredentialEnvKey)
		if ok {
			t.Error("expected false for an unrelated 403")
		}
	})
}

// Review finding 1555: under --json the typed *APIError must survive so
// BuildAPIErrorEnvelope can forward conductor's own `code`/`reason`
// fields to a machine consumer, while the text path still gets the
// R7-8 sentence.
func TestApplyRefusalHintPreservesTheJSONEnvelope(t *testing.T) {
	body := []byte(`{"error":"Forbidden","code":"authz.needs","reason":"security_key_required","decisionId":"d_3"}`)
	apiErr := &APIError{StatusCode: 403, Body: body}

	jsonErr := applyRefusalHint(apiErr, auth.CredentialRoid, true)
	envelope := BuildAPIErrorEnvelope(jsonErr)
	if envelope["statusCode"] != 403 {
		t.Errorf("envelope[statusCode] = %v, want 403", envelope["statusCode"])
	}
	if envelope["code"] != "authz.needs" {
		t.Errorf("envelope[code] = %v, want authz.needs", envelope["code"])
	}
	if envelope["reason"] != "security_key_required" {
		t.Errorf("envelope[reason] = %v, want security_key_required", envelope["reason"])
	}
	if envelope["decisionId"] != "d_3" {
		t.Errorf("envelope[decisionId] = %v, want d_3", envelope["decisionId"])
	}

	textErr := applyRefusalHint(apiErr, auth.CredentialRoid, false)
	if textErr.Error() != consoleSecurityKeyRefusal {
		t.Errorf("text error = %q, want the R7-8 sentence %q", textErr.Error(), consoleSecurityKeyRefusal)
	}
}

// FCR 2720: under --json a 401 lost its code, its reason and the recovery steps, because the text for a
// person replaced the typed error.
func TestA401KeepsItsFieldsUnderJSON(t *testing.T) {
	for _, row := range []struct {
		body string
		want map[string]any
	}{
		{`{"error":"Invalid token","code":"auth.revoked","reason":"revoked","revokedAt":"2026-01-02T03:04:05Z"}`,
			map[string]any{"error": "Invalid token", "code": "auth.revoked", "reason": "revoked", "revokedAt": "2026-01-02T03:04:05Z"}},
		{`{"error":"Invalid token","reason":"expired"}`, map[string]any{"error": "Invalid token", "reason": "expired"}},
		{`{"error":"Session ended","code":"auth.session_expired"}`, map[string]any{"error": "Session ended", "code": "auth.session_expired"}},
	} {
		srv := warnStub(t, http.StatusUnauthorized, row.body)
		warnEnv(t, localhostURL(srv.URL))
		def := manifest.Command{Command: "clusters/list", Method: http.MethodGet, Endpoint: "/:aid/clusters"}
		read := captureSplit(t)
		err := NewExecutor(localhostURL(srv.URL)).Execute(warnCmd(t, def, true, false), nil, def)
		stdout, _ := read()
		if err == nil {
			t.Fatalf("%s: a 401 must fail", row.body)
		}
		var got map[string]any
		if jErr := json.Unmarshal([]byte(stdout), &got); jErr != nil {
			t.Fatalf("%v\n%s", jErr, stdout)
		}
		row.want["statusCode"] = float64(http.StatusUnauthorized)
		for field, want := range row.want {
			if got[field] != want {
				t.Errorf("%s: %s = %v, want %v", row.body, field, got[field], want)
			}
		}
		if _, has := got["recovery"]; has != (got["code"] == "auth.session_expired") {
			t.Errorf("%s: recovery present = %v", row.body, has)
		}
	}
}
