package dynacmd

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/config"
)

// FCR 2673: a secret credential has no person who can confirm, so the CLI neither asks nor waits.
func TestASecretCredentialNeverStartsTheConfirmation(t *testing.T) {
	for _, source := range []string{"stored", "environment"} {
		t.Run(source, func(t *testing.T) {
			var paths []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				paths = append(paths, r.URL.Path)
				if strings.HasPrefix(r.URL.Path, "/cli/stepup/") {
					_, _ = w.Write([]byte(`{"state":"proven"}`))
					return
				}
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`{"error":{"requirement":"step_up","step_up_id":"su_x","step_up_url":"https://issuer.example.test/stepup/su_x"}}`))
			}))
			t.Cleanup(srv.Close)
			cfg := &config.Config{ConductorURL: srv.URL, AuthIssuer: srv.URL, AccountID: "acct1"}
			if source == "stored" {
				cfg.APIKey = "test-key"
			} else {
				t.Setenv("RUNOS_API_KEY", "test-key")
			}
			tc := stepUpTestCases[0]

			_, _, err := NewExecutor(srv.URL).dispatch(tc.cmdDef, nil, map[string]any{"name": "ci"}, "", cfg, "test-key")

			var refusal *APIError
			if !errors.As(err, &refusal) || refusal.StatusCode != http.StatusForbidden {
				t.Errorf("err = %v, want the refusal of the server", err)
			}
			if len(paths) != 1 {
				t.Errorf("requests = %v, want the one of the command", paths)
			}
		})
	}
}
