package cmd

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"
)

/*
`runos status` end to end, against a fake conductor and a fake identity service.

WHY THIS IS SEPARATE FROM THE UNIT TESTS. `applyAuthError` and `sessionProbeVerdict`
have tables of their own, and every one of those tables still passed when the CALL SITES were
reverted to the old behaviour. Pure functions nobody calls are worth nothing, and
that gap is exactly how a defect survives a green suite. These drive the real command and read the
JSON a caller actually receives.
*/

// statusJSON runs the real `runos status --json` and parses what it printed. The command writes to
// os.Stdout directly, so stdout is swapped for a pipe rather than a cobra buffer.
func statusJSON(t *testing.T) map[string]any {
	t.Helper()
	var runErr error
	out := captureStdout(t, func() {
		cmd := &cobra.Command{Use: "status", RunE: runCLIStatus}
		cmd.Flags().BoolP("json", "j", false, "")
		cmd.Flags().String("socket", "", "")
		cmd.SetArgs([]string{"--json", "--socket", "/nonexistent/runos-test.sock"})
		runErr = cmd.Execute()
	})
	if runErr != nil {
		t.Fatalf("status failed: %v\n%s", runErr, out)
	}

	var parsed map[string]any
	if err := json.Unmarshal([]byte(out), &parsed); err != nil {
		t.Fatalf("status did not print JSON: %v\n%s", err, out)
	}
	return parsed
}

// profileConductor answers the account-profile probe with one scripted reply. It is the identity
// service of a saved sign-in too.
func profileConductor(t *testing.T, status int, body string, expiresAt string) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(withFakeIdentity(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if expiresAt != "" {
			w.Header().Set("X-RunOS-Session-Expires-At", expiresAt)
		}
		respondJSON(w, status, body)
	})))
	t.Cleanup(server.Close)
	return server
}

/*
MEASURED ON A LIVE MACHINE, 2026-08-31.

An operator with a sign-in of one environment, pointed at the conductor of another, got this from
two commands seconds apart:

	$ runos clusters list
	Error: authentication refused (401): Invalid token
	$ runos status
	Authentication: ✓ Logged in

The identity service still gives a token, so the old code called it a working sign-in. Whether
CONDUCTOR accepts that token is a different question, and a 401 is the answer to it.
*/
func TestStatusDoesNotClaimASignInConductorRefuses(t *testing.T) {
	conductor := profileConductor(t, http.StatusUnauthorized, `{"error":"Invalid token"}`, "")
	writeConfig(t, conductor.URL, "aaaaa", true)

	status := statusJSON(t)

	if status["authenticated"] != false {
		t.Errorf("authenticated = %v, want false: conductor refuses every request", status["authenticated"])
	}
	message, _ := status["authError"].(string)
	if !strings.Contains(message, "runos login") {
		t.Errorf("authError must name the remedy, got %q", message)
	}
	if !strings.Contains(message, "Invalid token") {
		t.Errorf("authError must keep what conductor said, got %q", message)
	}
	/*
	 AND IT MUST NOT CALL THIS AN EXPIRY.

	 The live case that produced this test was a credential of one environment used against the
	 conductor of another. Nothing about it had expired; it was refused. Both
	 send the person to `runos login`, which is exactly why the distinction is easy to lose, and a
	 flag named `sessionExpired` that fires for a token refused as invalid is a lie a client will
	 later act on.
	*/
	if _, present := status["sessionExpired"]; present {
		t.Errorf("a refused token is not an expired session, got sessionExpired=%v", status["sessionExpired"])
	}
}

// A session that genuinely aged out keeps its own flag, which is what RunOS Desktop branches on.
func TestStatusFlagsAnAgedOutSessionDistinctly(t *testing.T) {
	conductor := profileConductor(t, http.StatusUnauthorized,
		`{"error":"Your session has expired. Run `+"`runos login`"+` to sign in again.","code":"auth.session_expired"}`, "")
	writeConfig(t, conductor.URL, "aaaaa", true)

	status := statusJSON(t)

	if status["authenticated"] != false || status["sessionExpired"] != true {
		t.Errorf("want authenticated=false and sessionExpired=true, got %v / %v",
			status["authenticated"], status["sessionExpired"])
	}
}

/*
A 403 is NOT a sign-out. The credential was accepted and one action was refused, and reporting that
as being signed out sends somebody to a browser to fix a permission.
*/
func TestStatusTreatsAForbiddenProbeAsSayingNothing(t *testing.T) {
	conductor := profileConductor(t, http.StatusForbidden, `{"error":"not allowed"}`, "")
	writeConfig(t, conductor.URL, "aaaaa", true)

	status := statusJSON(t)

	if status["authenticated"] != true {
		t.Errorf("authenticated = %v, want true: a permission refusal is not a sign-out", status["authenticated"])
	}
	if _, present := status["authError"]; present {
		t.Errorf("a 403 must not produce an authError, got %v", status["authError"])
	}
}

// The happy path also carries WHEN the session ends, so a client can warn before it does.
func TestStatusReportsWhenTheSessionEnds(t *testing.T) {
	conductor := profileConductor(t, http.StatusOK, `{"companyName":"Example"}`, "2030-01-01T00:00:00Z")
	writeConfig(t, conductor.URL, "aaaaa", true)

	status := statusJSON(t)

	if status["authenticated"] != true {
		t.Fatalf("authenticated = %v, want true", status["authenticated"])
	}
	if got, _ := status["sessionExpiresAt"].(string); !strings.HasPrefix(got, "2030-01-01") {
		t.Errorf("sessionExpiresAt = %q, want the header conductor stamped", got)
	}
}

/*
FCR160, wired up rather than unit tested.

The screenshot showed this in the RunOS Desktop menu bar:

	request failed: Post "https://...": context deadline exceeded (Client.Timeout exceeded while
	awaiting headers)

Conductor is not in that path, which is the first thing the report asked. It is the CLI's own request
for a new token, and it not completing says nothing about the sign-in.
*/
func TestStatusSeparatesAnUnreachableTokenServiceFromASignOut(t *testing.T) {
	conductor := profileConductor(t, http.StatusOK, `{}`, "")
	// A server that is closed immediately: every request fails in transport, like a dead link.
	dead := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	dead.Close()
	writeConfig(t, conductor.URL, "aaaaa", true)
	moveSignInTo(t, dead.URL)

	status := statusJSON(t)

	if status["authErrorKind"] != authErrorNetwork {
		t.Fatalf("authErrorKind = %v, want %q", status["authErrorKind"], authErrorNetwork)
	}
	message, _ := status["authError"].(string)
	for _, leak := range []string{"http://", "https://", "key=", "context deadline"} {
		if strings.Contains(message, leak) {
			t.Errorf("the sentence a person reads must not contain %q, got %q", leak, message)
		}
	}
	if !strings.Contains(strings.ToLower(message), "reach") {
		t.Errorf("must say the service could not be reached, got %q", message)
	}
	// The detail is kept for diagnosis, and it carries no credential.
	detail, _ := status["authErrorDetail"].(string)
	if !strings.Contains(detail, strings.TrimPrefix(dead.URL, "http://")) {
		t.Errorf("the address is what a bug report is built from, got %q", detail)
	}
	if strings.Contains(detail, "rt_fixture") {
		t.Errorf("a credential must never reach the detail, got %q", detail)
	}
}

// An answer that is no verdict on the sign-in is not a sign-out either: the service restarts or is
// busy, or a proxy or the sign-in page of a network answers in its place.
func TestStatusSeparatesAServiceInTroubleFromASignOut(t *testing.T) {
	const page = "<!DOCTYPE html><html><body>Accept the terms to continue</body></html>"
	for _, tc := range []struct {
		name   string
		status int
		body   string
	}{
		{"the service failing", http.StatusInternalServerError, `{"error":"server_error"}`},
		{"a proxy with no service behind it", http.StatusBadGateway, page},
		{"the service restarting", http.StatusServiceUnavailable, `{"code":"store_unavailable"}`},
		{"too many requests", http.StatusTooManyRequests, `{"error":"rate_limited"}`},
		{"a network that wants a sign-in", http.StatusNetworkAuthenticationRequired, page},
		{"a proxy that wants a sign-in", http.StatusProxyAuthRequired, page},
		{"a page in place of the service", http.StatusOK, page},
		{"an answer with no token", http.StatusOK, `{}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			conductor := profileConductor(t, http.StatusOK, `{}`, "")
			service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			t.Cleanup(service.Close)
			writeConfig(t, conductor.URL, "aaaaa", true)
			moveSignInTo(t, service.URL)

			status := statusJSON(t)

			if status["authenticated"] != false || status["authErrorKind"] != authErrorNetwork {
				t.Fatalf("authenticated = %v, kind = %v, want false and %q", status["authenticated"], status["authErrorKind"], authErrorNetwork)
			}
			message, _ := status["authError"].(string)
			if !strings.Contains(message, "unaffected") || strings.Contains(message, "runos login") {
				t.Errorf("the sentence must keep the sign-in, got %q", message)
			}
		})
	}
}

// The identity service refusing a new token IS a sign-out, and it gets the browser remedy.
func TestStatusReportsARefusedRefreshAsASignOut(t *testing.T) {
	conductor := profileConductor(t, http.StatusOK, `{}`, "")
	refusing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		respondJSON(w, http.StatusBadRequest, `{"error":"invalid_grant"}`)
	}))
	t.Cleanup(refusing.Close)
	writeConfig(t, conductor.URL, "aaaaa", true)
	moveSignInTo(t, refusing.URL)

	status := statusJSON(t)

	if status["authErrorKind"] != authErrorRejected {
		t.Fatalf("authErrorKind = %v, want %q", status["authErrorKind"], authErrorRejected)
	}
	if message, _ := status["authError"].(string); !strings.Contains(message, "runos login") {
		t.Errorf("must name the remedy, got %q", message)
	}
}

// A machine with no credentials at all says so plainly, and asks nobody.
func TestStatusOnASignedOutMachineSaysSoWithoutAskingAnyone(t *testing.T) {
	var reached bool
	conductor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached = true
		respondJSON(w, http.StatusOK, `{}`)
	}))
	t.Cleanup(conductor.Close)
	writeConfig(t, conductor.URL, "aaaaa", false)

	status := statusJSON(t)

	if status["authenticated"] != false {
		t.Errorf("authenticated = %v, want false", status["authenticated"])
	}
	if reached {
		t.Error("a machine with no credentials must not ask conductor anything")
	}
}

// statusText runs the real `runos status` (plain text) and returns stdout.
func statusText(t *testing.T) string {
	t.Helper()
	var runErr error
	out := captureStdout(t, func() {
		cmd := &cobra.Command{Use: "status", RunE: runCLIStatus}
		cmd.Flags().BoolP("json", "j", false, "")
		cmd.Flags().String("socket", "", "")
		cmd.SetArgs([]string{"--socket", "/nonexistent/runos-test.sock"})
		runErr = cmd.Execute()
	})
	if runErr != nil {
		t.Fatalf("status failed: %v\n%s", runErr, out)
	}
	return out
}

/*
Finding 1109, MEASURED against an isolated config carrying an invalid (never verified) secret
credential: the text output said "Authentication: ✓ Logged in" and, unconditionally, "Expires:
Never", which together read as a confirmed, healthy, indefinite session for a credential nothing
here ever checked. `runos status` makes no network call to verify a secret credential (by design,
so it works offline); the Expires line must say so, never assert the credential is valid or will
remain so.
*/
func TestStatusNeverClaimsAnUnverifiedSecretCredentialNeverExpires(t *testing.T) {
	writeStoredSecretConfig(t, profileConductor(t, http.StatusOK, `{}`, "").URL, "aaaaa")
	out := statusText(t)
	if strings.Contains(out, "Expires:    Never") {
		t.Errorf("an unverified stored secret must not be told it never expires:\n%s", out)
	}
	if !strings.Contains(out, "not tracked locally") {
		t.Errorf("expected the qualified expiry line for a secret credential, got:\n%s", out)
	}
}

// A browser sign-in that the server just accepted keeps the original, unqualified line: that path
// DOES make a network call, so "Expires: Never" is not an unverified guess there.
func TestStatusBrowserSignInKeepsTheUnqualifiedExpiryLine(t *testing.T) {
	writeConfig(t, profileConductor(t, http.StatusOK, `{}`, "").URL, "aaaaa", true)
	out := statusText(t)
	if !strings.Contains(out, "Expires:    Never") {
		t.Errorf("expected the unqualified Expires line for a verified sign-in, got:\n%s", out)
	}
}

/*
FCR 1578. Conductor bounds a browser sign-in and stamps the end on every response, and status
reads it. Only the JSON output carried it: the text Session block said "Expires: Never" beside a
session that ends in hours. The text output must print the end that conductor reported.
*/
func TestStatusTextPrintsTheSessionEndConductorReported(t *testing.T) {
	writeConfig(t, profileConductor(t, http.StatusOK, `{}`, "2030-01-01T00:00:00Z").URL, "aaaaa", true)
	out := statusText(t)
	if strings.Contains(out, "Expires:    Never") {
		t.Errorf("a session with a known end must not be told it never expires:\n%s", out)
	}
	want := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC).Local().Format("2006-01-02 15:04:05")
	if !strings.Contains(out, "Expires:    "+want) {
		t.Errorf("expected the Expires line to carry %q, got:\n%s", want, out)
	}
}

// FCR 2567: RUNOS_API_KEY is not stored, and the saved sign-in time belongs to another credential.
func TestStatusNamesTheEnvironmentAsTheCredentialSource(t *testing.T) {
	writeStoredSecretConfig(t, profileConductor(t, http.StatusOK, `{}`, "").URL, "aaaaa")
	t.Setenv("RUNOS_API_KEY", "env-secret")
	out := statusText(t)
	if !strings.Contains(out, "Signed in:  via RUNOS_API_KEY") || strings.Contains(out, "stored API credential") {
		t.Errorf("the session block does not name the environment variable:\n%s", out)
	}
}
