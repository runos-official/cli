package cmd

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/config"
)

// useMachineWithoutCommandList points the CLI at a server that answers
// both manifest routes with status, from an empty config directory. A
// cached list is written when cached is true.
func useMachineWithoutCommandList(t *testing.T, status int, cached bool) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case status != http.StatusOK:
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"error":"authz.denied","reason":"needs cli.manifest.account.list"}`))
		case strings.HasSuffix(r.URL.Path, "/cli/manifest-version"):
			_ = json.NewEncoder(w).Encode(map[string]string{"version": "45.3.0"})
		default:
			writeManifest(w, "45.3.0", "clusters/list")
		}
	}))
	t.Cleanup(srv.Close)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("RUNOS_CONFIG_DIR", filepath.Join(home, ".runos"))
	t.Setenv("RUNOS_API_KEY", "test-key")
	t.Setenv("RUNOS_ACCOUNT_ID", "acct1")
	t.Setenv("RUNOS_API_URL", srv.URL)
	dir, err := config.Dir()
	if err != nil {
		t.Fatal(err)
	}
	if !cached {
		return
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(`{"version":"45.0.0","commands":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
}

// FCR 3283, 2751: with no command list on the machine, the CLI called the
// list out of date with an empty version, or the API unreachable, and
// never said that the server had refused the list.
func TestAMissingCommandListIsNamedAsTheCause(t *testing.T) {
	rows := []struct {
		name    string
		status  int
		cached  bool
		err     string
		want    []string
		wantNot []string
	}{
		{
			name: "the server refuses the list", status: http.StatusForbidden, err: `unknown command "deploy" for "runos apps"`,
			want:    []string{"could not load its command list", "403", "needs cli.manifest.account.list", "runos manifest update"},
			wantNot: []string{"out of date", "could not reach the API"},
		},
		{
			name: "the next fetch succeeds", status: http.StatusOK, err: "unknown flag: --cid",
			want:    []string{"had no command list", "Run your command again"},
			wantNot: []string{"out of date", "it has ,"},
		},
		{
			name: "the session is refused", status: http.StatusUnauthorized, err: `unknown command "nodes" for "runos"`,
			want:    []string{"could not load its command list", "runos login"},
			wantNot: []string{"could not reach the API"},
		},
		{
			name: "a cached list, and the version is refused", status: http.StatusForbidden, cached: true, err: `unknown command "nodes" for "runos"`,
			want:    []string{"could not check whether your cached command list is current", "403"},
			wantNot: []string{"could not reach the API"},
		},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			useMachineWithoutCommandList(t, row.status, row.cached)
			out := captureStderr(t, func() { explainPossiblyStaleManifest(errors.New(row.err)) })
			for _, want := range row.want {
				if !strings.Contains(out, want) {
					t.Errorf("stderr does not say %q:\n%s", want, out)
				}
			}
			for _, not := range row.wantNot {
				if strings.Contains(out, not) {
					t.Errorf("stderr says %q:\n%s", not, out)
				}
			}
		})
	}
}
