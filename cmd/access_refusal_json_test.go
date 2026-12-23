package cmd

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/config"
	"github.com/runos-official/cli/internal/roidapi"
	"github.com/spf13/cobra"
)

// FCR 2612: the tests built the envelope of a refusal by hand, so nothing noticed when an access command
// stopped printing it. This one starts at accessSession and lets the server refuse.
func TestARefusedAccessCommandPrintsOneJSONObject(t *testing.T) {
	for _, row := range []struct {
		name   string
		status int
		body   string
		want   map[string]any
	}{
		{"malformed scope", 400, `{"code":"invalid_request","reason":"scope","scope":"acct/a1/x"}`, map[string]any{"code": "invalid_request", "reason": "scope", "scope": "acct/a1/x"}},
		{"unknown action", 400, `{"code":"invalid_request","reason":"action","action":"apps.fly"}`, map[string]any{"code": "invalid_request", "action": "apps.fly"}},
		{"delegation escalation", 403, `{"code":"delegation.escalation","reason":"scope","action":"apps.deploy","scope":"acct/a1"}`, map[string]any{"code": "delegation.escalation", "action": "apps.deploy", "scope": "acct/a1"}},
		{"another owner", 403, `{"code":"authz.denied","reason":"foreign_owner"}`, map[string]any{"code": "authz.denied", "reason": "foreign_owner"}},
		{"denied withdrawal", 403, `{"code":"authz.denied","reason":"not_grantor","action":"grants.revoke"}`, map[string]any{"code": "authz.denied", "action": "grants.revoke"}},
		{"stale", 412, `{"code":"precondition_failed","reason":"etag"}`, map[string]any{"code": "precondition_failed", "reason": "etag"}},
		// Without an address for the step-up, so that no browser opens.
		{"step-up", 403, `{"code":"authz.needs","requirement":"step_up","step_up_id":"su_1","action":"apps.deploy"}`, map[string]any{"code": "authz.needs", "requirement": "step_up", "step_up_id": "su_1", "action": "apps.deploy"}},
	} {
		for _, asJSON := range []bool{true, false} {
			name := row.name + "/text"
			if asJSON {
				name = row.name + "/json"
			}
			t.Run(name, func(t *testing.T) {
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					w.WriteHeader(row.status)
					_, _ = w.Write([]byte(`{"error":` + row.body + `}`))
				}))
				defer srv.Close()
				cmd, target := accessSessionAgainst(t, srv.URL, asJSON)

				var err error
				out := captureStdout(t, func() {
					_, err = target.do(roidapi.Call{Op: "revokeGrant", Params: map[string]string{"grant": "g1"}})
				})
				if err == nil {
					t.Fatal("a refusal returned no error, so the command would exit 0")
				}
				if !asJSON {
					if out != "" || cmd.SilenceErrors {
						t.Errorf("stdout %q, silenced %v: want the error as text only", out, cmd.SilenceErrors)
					}
					for name, value := range row.want {
						if text, _ := value.(string); !strings.Contains(err.Error(), text) {
							t.Errorf("the text lacks the %s %q: %v", name, text, err)
						}
					}
					return
				}
				var got map[string]any
				if jsonErr := json.Unmarshal([]byte(out), &got); jsonErr != nil {
					t.Fatalf("stdout is not one JSON object: %v\n%s", jsonErr, out)
				}
				if !cmd.SilenceErrors {
					t.Error("cobra would print the refusal a second time")
				}
				if got["status"] != float64(row.status) || got["error"] != err.Error() {
					t.Errorf("envelope = %v", got)
				}
				for name, value := range row.want {
					if got[name] != value {
						t.Errorf("%s = %v, want %v", name, got[name], value)
					}
				}
			})
		}
	}
}

// accessSessionAgainst opens the session of an access command for a saved sign-in at address.
func accessSessionAgainst(t *testing.T, address string, asJSON bool) (*cobra.Command, *accessTarget) {
	t.Helper()
	home := t.TempDir()
	for name, value := range map[string]string{"HOME": home, "USERPROFILE": home, "RUNOS_API_KEY": "", "RUNOS_API_URL": "", "RUNOS_ACCOUNT_ID": ""} {
		t.Setenv(name, value)
	}
	cfg := &config.Config{AccountID: "a1", AuthIssuer: address, ConductorURL: address, Roid: &config.RoidSignIn{Issuer: address, PersonID: "p1"}}
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	cmd := &cobra.Command{}
	cmd.Flags().String("account", "", "")
	cmd.Flags().Bool("json", asJSON, "")
	target, err := accessSession(cmd)
	if err != nil {
		t.Fatal(err)
	}
	// The saved sign-in holds no key, so the token is a fixed one.
	target.client = roidapi.New(address, func() (string, error) { return "at_test", nil })
	return cmd, target
}
