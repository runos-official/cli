package cmd

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/deploy"
)

const guardAppID = "ab123"

// runGuardDeploy runs one full CLI-upload deploy of guardAppID against
// fake, with the local secret file holding localSecret (nil: no file),
// and returns the error and everything written to stderr.
func runGuardDeploy(t *testing.T, fake *secretNamesFake, localSecret map[string]string, extraFlags map[string]string) (error, string) {
	t.Helper()
	srv := fake.serve(guardAppID)
	setupDeployTestEnv(t, srv.URL)
	yamlPath := writeDeployFixture(t, "app: demo\nid: "+guardAppID+"\ndeployType: cli\nport: 3000\n")
	if localSecret != nil {
		var b strings.Builder
		for k, v := range localSecret {
			b.WriteString(k + "=" + v + "\n")
		}
		secretPath := filepath.Join(filepath.Dir(yamlPath), ".runos.k1."+guardAppID+".env")
		if err := os.WriteFile(secretPath, []byte(b.String()), 0600); err != nil {
			t.Fatalf("write secret file: %v", err)
		}
	}
	c := newDeployTestCmd()
	flags := map[string]string{"config": yamlPath, "cid": "k1", "yes": "true"}
	for k, v := range extraFlags {
		flags[k] = v
	}
	for flag, val := range flags {
		if err := c.Flags().Set(flag, val); err != nil {
			t.Fatalf("set %s flag: %v", flag, err)
		}
	}
	var runErr error
	stderr := captureStderr(t, func() {
		stdout := captureStdout(t, func() { runErr = runDeploy(c, nil) })
		if strings.Contains(stdout, fixtureStoredValue) {
			t.Errorf("stdout carries a secret value:\n%s", stdout)
		}
	})
	if strings.Contains(stderr, fixtureStoredValue) {
		t.Errorf("stderr carries a secret value:\n%s", stderr)
	}
	if runErr != nil && strings.Contains(runErr.Error(), fixtureStoredValue) {
		t.Errorf("error carries a secret value: %v", runErr)
	}
	if n := fake.count(isSecretEnvKeysRoute); n != 0 {
		t.Errorf("GET .../secret-env-keys was requested %d times; this story's code must never request it", n)
	}
	return runErr, stderr
}

// TestRunDeploy_SecretDeletionGuard covers story 489 criterion 6 rows
// (a) to (f), plus rows with the retired --scoped flag: the guard is chosen by the
// server's answers, never by a flag, and refuses before any
// preparation request.
func TestRunDeploy_SecretDeletionGuard(t *testing.T) {
	userKeyState := func(caps string) string {
		return namesOnlyState([]string{"API_TOKEN", "DATABASE_URL"}, []string{"DATABASE_URL"}, caps)
	}
	cases := []struct {
		name        string
		valueStatus int
		values      map[string]string
		stateStatus int
		stateBody   string
		localSecret map[string]string
		flags       map[string]string
		wantRefuse  bool
		wantInErr   []string
	}{
		{
			name:        "a: names-only, envPreserved false, body lacks a user-set key",
			valueStatus: http.StatusForbidden, stateBody: userKeyState(`{"decideOnly":false,"envPreserved":false}`),
			wantRefuse: true, wantInErr: []string{"API_TOKEN", "secret"},
		},
		{
			name:        "a: names-only, capabilities member absent",
			valueStatus: http.StatusForbidden, stateBody: userKeyState(""),
			wantRefuse: true, wantInErr: []string{"API_TOKEN"},
		},
		{
			name:        "a: names-only 401, body lacks a user-set key",
			valueStatus: http.StatusUnauthorized, stateBody: userKeyState(`{"envPreserved":false}`),
			wantRefuse: true, wantInErr: []string{"API_TOKEN"},
		},
		{
			name:        "a: --force does not override",
			valueStatus: http.StatusForbidden, stateBody: userKeyState(`{"envPreserved":false}`),
			flags:      map[string]string{"force": "true"},
			wantRefuse: true, wantInErr: []string{"API_TOKEN"},
		},
		{
			name:        "a: local file holds other keys only",
			valueStatus: http.StatusForbidden, stateBody: userKeyState(`{"envPreserved":false}`),
			localSecret: map[string]string{"OTHER": "x"},
			wantRefuse:  true, wantInErr: []string{"API_TOKEN"},
		},
		{
			name:        "b: names-only, envPreserved true",
			valueStatus: http.StatusForbidden, stateBody: userKeyState(`{"decideOnly":false,"envPreserved":true}`),
		},
		{
			name:        "c: names-only, body carries every user-set key",
			valueStatus: http.StatusForbidden, stateBody: userKeyState(`{"envPreserved":false}`),
			localSecret: map[string]string{"API_TOKEN": "local-value"},
		},
		{
			name:        "d: value read allowed",
			valueStatus: http.StatusOK, values: map[string]string{"API_TOKEN": fixtureStoredValue},
		},
		{
			name:        "e: names-only, deploy-state 404",
			valueStatus: http.StatusForbidden, stateStatus: http.StatusNotFound,
			wantRefuse: true, wantInErr: []string{"names"},
		},
		{
			name:        "f: names-only, server holds only platform-injected keys",
			valueStatus: http.StatusForbidden, stateBody: namesOnlyState([]string{"DATABASE_URL"}, []string{"DATABASE_URL"}, `{"envPreserved":false}`),
		},
		{
			name:        "f: names-only, server holds no secret keys",
			valueStatus: http.StatusForbidden, stateBody: namesOnlyState([]string{}, []string{}, `{"envPreserved":false}`),
		},
		{
			name:        "error: value read 500",
			valueStatus: http.StatusInternalServerError,
			wantRefuse:  true, wantInErr: []string{"500"},
		},
		{
			name:        "error: value read transport failure",
			valueStatus: -1,
			wantRefuse:  true,
		},
		{
			name:        "error: deploy-state 500 in names-only mode",
			valueStatus: http.StatusForbidden, stateStatus: http.StatusInternalServerError,
			wantRefuse: true, wantInErr: []string{"500"},
		},
		{
			name:        "error: deploy-state 403 in names-only mode",
			valueStatus: http.StatusForbidden, stateStatus: http.StatusForbidden,
			wantRefuse: true,
		},
		{
			name:        "retired flag a: same refusal with --scoped passed",
			valueStatus: http.StatusForbidden, stateBody: userKeyState(`{"envPreserved":false}`),
			flags:      map[string]string{"scoped": "true"},
			wantRefuse: true, wantInErr: []string{"API_TOKEN"},
		},
		{
			name:        "retired flag e: deploy-state 404 with --scoped passed",
			valueStatus: http.StatusForbidden, stateStatus: http.StatusNotFound,
			flags:      map[string]string{"scoped": "true"},
			wantRefuse: true,
		},
		{
			name:        "retired flag b: envPreserved true with --scoped passed",
			valueStatus: http.StatusForbidden, stateBody: userKeyState(`{"envPreserved":true}`),
			flags: map[string]string{"scoped": "true"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := &secretNamesFake{t: t, valueStatus: tc.valueStatus, values: tc.values, stateStatus: tc.stateStatus, stateBody: tc.stateBody}
			err, _ := runGuardDeploy(t, fake, tc.localSecret, tc.flags)
			prepares := fake.count(isPrepareRoute)
			if tc.wantRefuse {
				if err == nil {
					t.Fatalf("deploy proceeded; want a refusal (prepare requests: %d)", prepares)
				}
				if prepares != 0 {
					t.Errorf("preparation requests = %d, want 0", prepares)
				}
				for _, want := range tc.wantInErr {
					if !strings.Contains(err.Error(), want) {
						t.Errorf("refusal %q does not name %q", err.Error(), want)
					}
				}
				return
			}
			if err != nil {
				t.Fatalf("deploy refused: %v", err)
			}
			if prepares != 1 {
				t.Errorf("preparation requests = %d, want 1", prepares)
			}
			for _, body := range fake.prepareBodys {
				if strings.Contains(body, `"customSecretEnvVars":{}`) {
					t.Errorf("preparation body carries an empty secret map; absent must stay absent: %s", body)
				}
			}
		})
	}
}

// TestSecretDeletionRisk is the decision table of the guard (story 489
// plan 4.4), one row per case.
func TestSecretDeletionRisk(t *testing.T) {
	names := func(preserved bool, keys, injected []string) deploy.SecretEnvRead {
		return deploy.SecretEnvRead{Mode: deploy.SecretEnvNames, Keys: keys, PlatformInjectedKeys: injected, EnvPreserved: preserved}
	}
	cases := []struct {
		name       string
		read       deploy.SecretEnvRead
		readErr    error
		body       map[string]string
		wantRefuse bool
		wantKeys   []string
	}{
		{name: "values, body empty", read: deploy.SecretEnvRead{Mode: deploy.SecretEnvValues, Values: map[string]string{"A": "v"}}},
		{name: "names, envPreserved", read: names(true, []string{"A"}, nil)},
		{name: "names, body carries every user key", read: names(false, []string{"A", "DB"}, []string{"DB"}), body: map[string]string{"A": "x"}},
		{name: "names, only platform-injected keys", read: names(false, []string{"DB"}, []string{"DB"})},
		{name: "names, user keys missing", read: names(false, []string{"B", "A", "C"}, nil), body: map[string]string{"C": "x"}, wantRefuse: true, wantKeys: []string{"A", "B"}},
		{name: "names unavailable", read: deploy.SecretEnvRead{Mode: deploy.SecretEnvNamesUnavailable}, wantRefuse: true},
		{name: "read error 500", readErr: &deploy.APIError{StatusCode: 500}, wantRefuse: true},
		{name: "read error transport", readErr: errors.New("request failed"), wantRefuse: true},
		{name: "read 404: no stored secrets yet", readErr: &deploy.APIError{StatusCode: 404}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			refuse, keys, reason := secretDeletionRisk(tc.read, tc.readErr, tc.body)
			if refuse != tc.wantRefuse {
				t.Fatalf("refuse = %v (%s), want %v", refuse, reason, tc.wantRefuse)
			}
			if strings.Join(keys, ",") != strings.Join(tc.wantKeys, ",") {
				t.Errorf("keys = %v, want %v", keys, tc.wantKeys)
			}
			if refuse && reason == "" {
				t.Error("a refusal carries no reason")
			}
		})
	}
}
