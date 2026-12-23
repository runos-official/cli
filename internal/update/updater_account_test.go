package update

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/config"
)

// FCR 2706: the version check read the account from the config file only,
// so a run with RUNOS_API_KEY and RUNOS_ACCOUNT_ID could not use it.
func TestTheVersionCheckTakesTheAccountFromTheEnvironment(t *testing.T) {
	rows := []struct {
		name, env, stored string
		wantPath, wantErr string
	}{
		{name: "the environment names it", env: "acct1", wantPath: "/acct1" + configEndpoint},
		{name: "the environment wins", env: "acct1", stored: "acct2", wantPath: "/acct1" + configEndpoint},
		{name: "the config names it", stored: "acct2", wantPath: "/acct2" + configEndpoint},
		{name: "nothing names it", wantErr: "set RUNOS_ACCOUNT_ID"},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			path := ""
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				path = r.URL.Path
				_, _ = w.Write([]byte(`{"key":"CLI_VERSION","value":"9.9.9"}`))
			}))
			defer srv.Close()
			t.Setenv("RUNOS_ACCOUNT_ID", row.env)
			u := &Updater{baseURL: srv.URL, httpClient: srv.Client(), token: "tok", cfg: &config.Config{AccountID: row.stored}}

			got, err := u.FetchLatestVersion()
			if row.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), row.wantErr) || path != "" {
					t.Errorf("err = %v (request %q), want one that contains %q and no request", err, path, row.wantErr)
				}
				return
			}
			if err != nil || got != "9.9.9" || path != row.wantPath {
				t.Errorf("got %q from %q, err %v; want 9.9.9 from %q", got, path, err, row.wantPath)
			}
		})
	}
}
