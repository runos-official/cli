package mcp

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/runos-official/cli/internal/config"
	"github.com/runos-official/cli/internal/manifest"
)

// FCR 3285: a running server kept the API address of its start and read the account and the
// credential from the saved sign-in, so the credential of a new environment went to the old API.
func TestARunningServerSendsNoCredentialToAnotherAPI(t *testing.T) {
	const credential = "credential-of-b"
	var toA, toB atomic.Int32
	count := func(n *atomic.Int32) *httptest.Server {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			n.Add(1)
			_, _ = w.Write([]byte(`{}`))
		}))
		t.Cleanup(srv.Close)
		return srv
	}
	a, b := count(&toA), count(&toB)
	setupEntryPointConfig(t, a.URL)
	m := &manifest.Manifest{Commands: []manifest.Command{{Command: "integrations/list", Method: http.MethodGet, Endpoint: "/:aid/integrations"}}}
	e := NewCommandExecutor(m, a.URL)
	if _, err := e.Execute("integrations_list", map[string]any{}); err != nil || toA.Load() != 1 {
		t.Fatalf("setup: err = %v, requests = %d", err, toA.Load())
	}

	// Another account on the same API is one sign-in still.
	if err := (&config.Config{ConductorURL: a.URL, AccountID: "acct2", APIKey: "other"}).Save(); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Execute("integrations_list", map[string]any{}); err != nil || toA.Load() != 2 {
		t.Fatalf("another account on the same API: err = %v, requests = %d", err, toA.Load())
	}

	if err := (&config.Config{ConductorURL: b.URL, AccountID: "acctb", APIKey: credential}).Save(); err != nil {
		t.Fatal(err)
	}
	_, err := e.Execute("integrations_list", map[string]any{})
	if toA.Load() != 2 || toB.Load() != 0 {
		t.Errorf("requests after the switch: %d to the old API, %d to the new one", toA.Load()-2, toB.Load())
	}
	if err == nil || !strings.Contains(err.Error(), "Restart this MCP server") || !strings.Contains(err.Error(), b.URL) || strings.Contains(err.Error(), credential) {
		t.Errorf("err = %v", err)
	}
}
