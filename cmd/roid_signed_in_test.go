package cmd

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/runos-official/cli/internal/auth"
	"github.com/runos-official/cli/internal/config"
)

// signedInRoid saves a config that is signed in to account aaaaa through a fake identity service,
// whose person is a member of accounts. The service also is the API server; next answers the
// paths that the sign-in does not use.
func signedInRoid(t *testing.T, accounts []string, next http.Handler) *config.Config {
	t.Helper()
	list, err := json.Marshal(map[string]any{"accounts": accounts})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/device/authorize":
			respondJSON(w, http.StatusOK, `{"device_code":"synthetic-device","user_code":"TEST","expires_in":600}`)
		case "/device/token", "/cli/token":
			respondJSON(w, http.StatusOK, `{"access_token":"at_fixture","refresh_token":"rt_fixture","expires_in":600}`)
		case "/v1/me":
			respondJSON(w, http.StatusOK, `{"person_id":"p_fixture"}`)
		case "/user/accounts":
			respondJSON(w, http.StatusOK, string(list))
		default:
			next.ServeHTTP(w, r)
		}
	}))
	t.Cleanup(server.Close)
	writeConfig(t, server.URL, "aaaaa", false)
	t.Setenv("RUNOS_API_URL", "")
	t.Setenv("RUNOS_ACCOUNT_ID", "")
	t.Setenv(auth.PassphraseEnvVar, "synthetic passphrase")
	prepareRoidStore(t)
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	cfg.AuthIssuer = server.URL
	session, err := auth.RoidSession(cfg)
	if err != nil {
		t.Fatal(err)
	}
	session.Client.Sleep = func(time.Duration) {}
	identity, err := session.Login(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ApplyRoidLogin(server.URL, identity.PersonID, "aaaaa", "")
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	return cfg
}
