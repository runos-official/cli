package mcp

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/config"
	"github.com/runos-official/cli/internal/manifest"
)

// FCR 1574: a tool that returns a credential hides it until the caller asks with reveal=true.

func revealCommand(command, method, endpoint, tier string) manifest.Command {
	return manifest.Command{
		Command: command, Method: method, Endpoint: endpoint, MCP: []string{tier}, Description: "Read it.",
		Input:  &manifest.Input{Fields: []manifest.Field{{Name: "id", Type: "string", Positional: true, Required: true}}},
		Output: &manifest.Output{Type: "object", Fields: []manifest.OutputField{{Name: "username"}, {Name: "password"}}},
	}
}

func revealExecutor(t *testing.T, cmd manifest.Command) (*CommandExecutor, *[]string) {
	t.Helper()
	return revealExecutorAnswering(t, cmd, `{"username":"admin","password":"fixture-value"}`)
}

func revealExecutorAnswering(t *testing.T, cmd manifest.Command, answer string) (*CommandExecutor, *[]string) {
	t.Helper()
	calls := &[]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*calls = append(*calls, r.Method+" "+r.URL.RequestURI())
		_, _ = w.Write([]byte(answer))
	}))
	t.Cleanup(srv.Close)
	t.Setenv("HOME", t.TempDir())
	for _, name := range []string{"RUNOS_API_KEY", "RUNOS_API_URL", "RUNOS_ACCOUNT_ID", "RUNOS_CLUSTER_ID"} {
		t.Setenv(name, "")
	}
	cfg := &config.Config{ConductorURL: srv.URL, AccountID: "acct1", APIKey: "test-token", DefaultClusterID: "dflt"}
	if err := cfg.Save(); err != nil {
		t.Fatalf("save the config: %v", err)
	}
	return NewCommandExecutor(&manifest.Manifest{Commands: []manifest.Command{cmd}}, srv.URL), calls
}

func TestSecretToolsHideTheValueUntilReveal(t *testing.T) {
	cases := []struct {
		command, method, endpoint, want string
	}{
		{"services/postgresql/{id}/admin-credentials", http.MethodGet, "/:aid/:cid/services/postgresql/:id/admin-credentials", "GET /acct1/dflt/services/postgresql/svc1/admin-credentials"},
		{"services/harbor/{id}/credentials", http.MethodGet, "/:aid/:cid/services/harbor/:id/credentials", "GET /acct1/dflt/services/harbor/svc1/credentials"},
		{"apps/secret-env-vars", http.MethodGet, "/:aid/:cid/apps/:id/secret-env-vars", "GET /acct1/dflt/apps/svc1/secret-env-vars"},
		{"integrations/github-arc/token", http.MethodPost, "/:aid/integrations/:id/token", "POST /acct1/integrations/svc1/token"},
		// A tool nobody has classified yet is hidden too.
		{"services/newtype/{id}/something", http.MethodGet, "/:aid/:cid/services/newtype/:id/something", "GET /acct1/dflt/services/newtype/svc1/something"},
	}
	for _, tc := range cases {
		t.Run(tc.command, func(t *testing.T) {
			executor, calls := revealExecutor(t, revealCommand(tc.command, tc.method, tc.endpoint, "sensitive_read"))
			tool := manifestToolName(tc.command)

			for _, reveal := range []any{nil, false, "true", 1} {
				args := map[string]any{"id": "svc1"}
				if reveal != nil {
					args[revealArgName] = reveal
				}
				result, err := executor.Execute(tool, args)
				if err == nil {
					t.Fatalf("reveal=%#v: the call was accepted: %s", reveal, result)
				}
				for _, part := range []string{"reveal=true", "username, password"} {
					if !strings.Contains(err.Error(), part) {
						t.Errorf("reveal=%#v: the refusal does not say %q: %v", reveal, part, err)
					}
				}
			}
			if len(*calls) != 0 {
				t.Fatalf("a hidden read reached the server: %q", *calls)
			}

			result, err := executor.Execute(tool, map[string]any{"id": "svc1", revealArgName: true})
			if err != nil || !strings.Contains(result, "fixture-value") {
				t.Fatalf("reveal=true: result %q, error %v", result, err)
			}
			if len(*calls) != 1 || (*calls)[0] != tc.want {
				t.Errorf("requests = %q, want [%q]: reveal must not reach the wire", *calls, tc.want)
			}
		})
	}
}

func TestOtherToolsNeedNoReveal(t *testing.T) {
	for _, tc := range []struct{ command, tier string }{
		{"services/postgresql/{id}/show", "read"},
		{"services/valkey/{id}/data", "sensitive_read"},
		{"services/minio/{id}/get-object", "sensitive_read"},
	} {
		t.Run(tc.command, func(t *testing.T) {
			executor, calls := revealExecutor(t, revealCommand(tc.command, http.MethodGet, "/:aid/:cid/x/:id", tc.tier))
			if _, err := executor.Execute(manifestToolName(tc.command), map[string]any{"id": "svc1"}); err != nil {
				t.Fatalf("the call was refused: %v", err)
			}
			if len(*calls) != 1 {
				t.Errorf("requests = %q, want one", *calls)
			}
		})
	}
}

func TestToolListOffersRevealOnSecretTools(t *testing.T) {
	srv := newTestServer("sensitive_read", &mockExecutor{result: "ok"})
	srv.manifest.Commands = []manifest.Command{
		revealCommand("services/postgresql/{id}/admin-credentials", http.MethodGet, "/:aid/:cid/services/postgresql/:id/admin-credentials", "sensitive_read"),
		revealCommand("services/valkey/{id}/data", http.MethodGet, "/:aid/:cid/services/valkey/:id/data", "sensitive_read"),
	}
	seen := map[string]Tool{}
	for _, tool := range srv.buildTools() {
		seen[tool.Name] = tool
	}
	secret, content := seen["services_postgresql_admin-credentials"], seen["services_valkey_data"]
	if prop, ok := secret.InputSchema.Properties[revealArgName]; !ok || prop.Type != "boolean" || prop.Default != false {
		t.Errorf("the secret tool does not offer reveal, default false: %+v", secret.InputSchema.Properties)
	}
	if contains(secret.InputSchema.Required, revealArgName) {
		t.Error("reveal must stay optional: a call without it is answered with how to ask")
	}
	if !strings.Contains(secret.Description, "reveal=true") {
		t.Errorf("the description does not name reveal: %q", secret.Description)
	}
	if _, ok := content.InputSchema.Properties[revealArgName]; ok || content.Name == "" {
		t.Errorf("services_valkey_data must be listed without reveal: %+v", content)
	}
}

// A create that finds the user there answers the password in use. That one is
// hidden like any read of it; a password the call just made is shown, because
// this is the moment to hand it over.
func TestCreateDatabaseHidesAPasswordAlreadyInUse(t *testing.T) {
	const kept, made = `{"username":"u","password":"fixture-value","passwordReused":true}`, `{"username":"u","password":"fixture-value","passwordReused":false}`
	cases := []struct {
		name, answer string
		reveal       any
		shown        bool
	}{
		{"kept", kept, nil, false},
		{"kept, reveal is not a boolean", kept, "true", false},
		{"kept, revealed", kept, true, true},
		{"new", made, nil, true},
		// An older server does not say which it is.
		{"unknown", `{"username":"u","password":"fixture-value"}`, nil, false},
		{"unknown, also in the URLs", `{"username":"u","password":"fixture-value","connections":{"internal":{"rw":"mysql://u:fixture-value@db:3306/d"}}}`, nil, false},
		{"unknown, not a boolean", `{"password":"fixture-value","passwordReused":"false"}`, nil, false},
		{"not an object", `["fixture-value"]`, nil, false},
		{"not JSON", `password fixture-value`, nil, false},
		{"not JSON, revealed", `password fixture-value`, true, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cmd := revealCommand("services/mysql/{id}/create-database", http.MethodPatch, "/:aid/:cid/services/mysql/:id/create-database", "sensitive_write")
			executor, calls := revealExecutorAnswering(t, cmd, tc.answer)
			args := map[string]any{"id": "svc1"}
			if tc.reveal != nil {
				args[revealArgName] = tc.reveal
			}
			result, err := executor.Execute("services_mysql_create-database", args)
			if err != nil {
				t.Fatalf("the database was made, so the call must not fail: %v", err)
			}
			if got := strings.Contains(result, "fixture-value"); got != tc.shown {
				t.Errorf("password shown = %v, want %v: %s", got, tc.shown, result)
			}
			if !tc.shown && (!strings.Contains(result, "services_mysql_user-credentials") || !strings.Contains(result, "reveal=true")) {
				t.Errorf("the answer does not say how to read the password: %s", result)
			}
			if len(*calls) != 1 || strings.Contains((*calls)[0], "reveal") {
				t.Errorf("requests = %q, want one without reveal", *calls)
			}
		})
	}
}

func TestCreateDatabaseOffersReveal(t *testing.T) {
	srv := newTestServer("sensitive_write", &mockExecutor{result: "ok"})
	srv.manifest.Commands = []manifest.Command{
		revealCommand("services/mysql/{id}/create-database", http.MethodPatch, "/:aid/:cid/services/mysql/:id/create-database", "sensitive_write"),
		revealCommand("services/postgresql/{id}/create-database", http.MethodPatch, "/:aid/:cid/services/postgresql/:id/create-database", "sensitive_write"),
	}
	seen := map[string]Tool{}
	for _, tool := range srv.buildTools() {
		seen[tool.Name] = tool
	}
	mysql, postgres := seen["services_mysql_create-database"], seen["services_postgresql_create-database"]
	if prop, ok := mysql.InputSchema.Properties[revealArgName]; !ok || prop.Type != "boolean" || !strings.Contains(mysql.Description, "reveal=true") {
		t.Errorf("the MySQL tool does not offer reveal: %+v", mysql)
	}
	if _, ok := postgres.InputSchema.Properties[revealArgName]; ok || postgres.Name == "" {
		t.Errorf("the PostgreSQL tool always makes a new password and needs no reveal: %+v", postgres)
	}
}
