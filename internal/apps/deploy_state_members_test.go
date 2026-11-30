package apps

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/deploy"
)

// stateMembersFixture holds one app's state as inner values (contract
// D). The per-reader server below wraps each in its route's envelope.
var stateMembersFixture = map[string]any{
	"app":         map[string]any{"id": "ab123", "name": "demo", "replicas": float64(2), "deployType": "cli"},
	"envVars":     map[string]string{"LOG_LEVEL": "info"},
	"secretFiles": []any{map[string]any{"filename": "cert.pem", "mountPath": "/etc/certs", "md5": "abc"}},
	"overrides":   []any{map[string]any{"id": "ov1", "name": "patch", "enabled": true, "data": "eA=="}},
	"requires":    map[string]any{"db": map[string]any{"id": "pg1", "type": "postgresql", "env": map[string]string{"DATABASE_URL": "uri"}}},
	"cliArchives": map[string]any{"cid": "k1", "appId": "ab123", "archives": []any{map[string]any{"cliUploadId": "u1", "pushTime": "2026-01-01T00:00:00Z"}}},
}

func perReaderServer(t *testing.T) *Service {
	t.Helper()
	envelope := map[string]func() any{
		"":              func() any { return stateMembersFixture["app"] },
		"/env-vars":     func() any { return map[string]any{"envVars": stateMembersFixture["envVars"]} },
		"/secret-files": func() any { return map[string]any{"files": stateMembersFixture["secretFiles"]} },
		"/overrides":    func() any { return map[string]any{"overrides": stateMembersFixture["overrides"]} },
		"/requires":     func() any { return stateMembersFixture["requires"] },
		"/cli-archives": func() any { return stateMembersFixture["cliArchives"] },
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := envelope[strings.TrimPrefix(r.URL.Path, "/acc1/k1/apps/ab123")]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		json.NewEncoder(w).Encode(body())
	}))
	t.Cleanup(srv.Close)
	return NewService(srv.URL, "tok", "k1", "acc1")
}

func stateFromFixture(t *testing.T, fixture map[string]any) *deploy.DeployState {
	t.Helper()
	b, err := json.Marshal(fixture)
	if err != nil {
		t.Fatal(err)
	}
	var st deploy.DeployState
	if err := json.Unmarshal(b, &st); err != nil {
		t.Fatal(err)
	}
	return &st
}

// TestStateMembers_EqualThePerReaderRoutes: each member of contract D
// decodes to the value its per-reader route's method returns, so the
// drift report cannot tell the two sources apart.
func TestStateMembers_EqualThePerReaderRoutes(t *testing.T) {
	svc := perReaderServer(t)
	st := stateFromFixture(t, stateMembersFixture)
	cases := []struct {
		member    string
		perReader func() (any, error)
		fromState func() (any, error)
	}{
		{"app", func() (any, error) { return svc.GetApp("ab123") }, func() (any, error) { return StateApp(st) }},
		{"envVars", func() (any, error) { return svc.GetAppEnvVars("ab123") }, func() (any, error) { return StateEnvVars(st) }},
		{"secretFiles", func() (any, error) { return svc.ListSecretFiles("ab123") }, func() (any, error) { return StateSecretFiles(st) }},
		{"overrides", func() (any, error) { return svc.ListOverrides("ab123") }, func() (any, error) { return StateOverrides(st) }},
		{"requires", func() (any, error) { return svc.GetAppRequires("ab123") }, func() (any, error) { return StateRequires(st) }},
		{"cliArchives", func() (any, error) { return svc.ListCliArchives("ab123") }, func() (any, error) { return StateCliArchives(st) }},
	}
	for _, tc := range cases {
		t.Run(tc.member, func(t *testing.T) {
			want, err := tc.perReader()
			if err != nil {
				t.Fatalf("per-reader: %v", err)
			}
			got, err := tc.fromState()
			if err != nil {
				t.Fatalf("from state: %v", err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("from state = %#v\nper-reader = %#v", got, want)
			}
		})
	}
}

// TestStateMembers_AbsentMemberIsAnError: an answer without a member, or
// with null, never decodes as empty data.
func TestStateMembers_AbsentMemberIsAnError(t *testing.T) {
	st := stateFromFixture(t, map[string]any{"app": nil})
	for name, decode := range map[string]func() error{
		"app":         func() error { _, err := StateApp(st); return err },
		"envVars":     func() error { _, err := StateEnvVars(st); return err },
		"secretFiles": func() error { _, err := StateSecretFiles(st); return err },
		"overrides":   func() error { _, err := StateOverrides(st); return err },
		"requires":    func() error { _, err := StateRequires(st); return err },
		"cliArchives": func() error { _, err := StateCliArchives(st); return err },
	} {
		if err := decode(); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: err = %v, want an error naming the member", name, err)
		}
	}
}

// TestStateMembers_EmptyValuesStayEmpty: an app with no state answers
// empty members, which decode to the per-reader routes' empty values.
func TestStateMembers_EmptyValuesStayEmpty(t *testing.T) {
	st := stateFromFixture(t, map[string]any{
		"envVars": map[string]string{}, "secretFiles": []any{}, "overrides": []any{},
		"requires": map[string]any{}, "cliArchives": map[string]any{"archives": []any{}},
	})
	if env, err := StateEnvVars(st); err != nil || len(env) != 0 {
		t.Errorf("envVars = %v, %v", env, err)
	}
	if files, err := StateSecretFiles(st); err != nil || len(files) != 0 {
		t.Errorf("secretFiles = %v, %v", files, err)
	}
	if ovs, err := StateOverrides(st); err != nil || len(ovs) != 0 {
		t.Errorf("overrides = %v, %v", ovs, err)
	}
	if req, err := StateRequires(st); err != nil || req == nil || len(req) != 0 {
		t.Errorf("requires = %v, %v; want an empty, non-nil map", req, err)
	}
	if arch, err := StateCliArchives(st); err != nil || len(arch) != 0 {
		t.Errorf("cliArchives = %v, %v", arch, err)
	}
}
