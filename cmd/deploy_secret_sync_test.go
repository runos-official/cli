package cmd

import (
	"bytes"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/deploy"
)

// syncFixture writes a yaml and (optionally) a local secret file into a
// fresh directory and returns their paths.
func syncFixture(t *testing.T, localSecret string) (yamlPath, secretPath string) {
	t.Helper()
	dir := t.TempDir()
	yamlPath = filepath.Join(dir, "runos.yaml")
	if err := os.WriteFile(yamlPath, []byte("app: demo\nid: ab123\ndeployType: cli\nport: 3000\n"), 0o644); err != nil {
		t.Fatalf("write yaml: %v", err)
	}
	secretPath = filepath.Join(dir, ".runos.k1.ab123.env")
	if localSecret != "" {
		if err := os.WriteFile(secretPath, []byte(localSecret), 0o600); err != nil {
			t.Fatalf("write secret file: %v", err)
		}
	}
	return yamlPath, secretPath
}

func readOrNil(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return b
}

// TestSyncAppState_NamesOnlyWritesNothing is story 489 criteria 1 and 2
// for the env sync: with the value read refused and key names from
// deploy-state, the sync completes, names the server-only keys, and the
// local secret file is byte-equal before and after, and the yaml gains
// no secretEnv reference to a file that does not exist.
func TestSyncAppState_NamesOnlyWritesNothing(t *testing.T) {
	for _, tc := range []struct {
		name        string
		localSecret string
	}{
		{"local file exists", "LOCAL_ONLY=local-value\n"},
		{"local file absent", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := &secretNamesFake{
				t:           t,
				valueStatus: http.StatusForbidden,
				stateBody:   namesOnlyState([]string{"API_TOKEN", "DATABASE_URL"}, []string{"DATABASE_URL"}, `{"envPreserved":false}`),
			}
			srv := fake.serve("ab123")
			yamlPath, secretPath := syncFixture(t, tc.localSecret)
			yamlBefore := readOrNil(t, yamlPath)
			secretBefore := readOrNil(t, secretPath)

			cfg, err := deploy.LoadConfig(yamlPath)
			if err != nil {
				t.Fatalf("load config: %v", err)
			}
			svc := deploy.NewService(srv.URL, "tok", "k1", "acc1")
			var res *syncResult
			var syncErr error
			stderr := captureStderr(t, func() {
				res, syncErr = syncAppState(diskFiles(), testStatePhase(svc, srv.URL), cfg, yamlPath, "k1", keepYAMLIDs)
			})
			if syncErr != nil {
				t.Fatalf("syncAppState: %v", syncErr)
			}
			if res == nil {
				t.Fatal("nil result")
			}
			if got := readOrNil(t, secretPath); !bytes.Equal(got, secretBefore) {
				t.Errorf("local secret file changed:\nbefore=%q\nafter=%q", secretBefore, got)
			}
			// The sync's own path bookkeeping (ResolveEnvFiles: the plain
			// env path, and the secret path only for a file that already
			// exists) predates this story. A names-only sync must add no
			// secretEnv reference beyond that.
			yamlAfter := readOrNil(t, yamlPath)
			wantSecretRef := secretBefore != nil
			if got := bytes.Contains(yamlAfter, []byte("secretEnv:")); got != wantSecretRef {
				t.Errorf("yaml secretEnv reference present = %v, want %v:\nbefore=%q\nafter=%q", got, wantSecretRef, yamlBefore, yamlAfter)
			}
			if !strings.Contains(stderr, "API_TOKEN") {
				t.Errorf("sync note does not name the server-only key API_TOKEN:\n%s", stderr)
			}
			if strings.Contains(stderr, "DATABASE_URL") {
				t.Errorf("sync note names a platform-injected key:\n%s", stderr)
			}
			if !strings.Contains(stderr, "not synced") {
				t.Errorf("sync note does not say secret values were not synced:\n%s", stderr)
			}
			if strings.Contains(stderr, fixtureStoredValue) {
				t.Errorf("stderr carries a secret value:\n%s", stderr)
			}
			if n := fake.count(isSecretEnvKeysRoute); n != 0 {
				t.Errorf("GET .../secret-env-keys requested %d times", n)
			}
		})
	}
}

// TestSyncAppState_ValueReadErrorIsAnError is story 489 criterion 5 for
// the env sync: a 5xx or a transport failure on either read is printed
// as an error, never as "not allowed" and never as "no secrets".
func TestSyncAppState_ValueReadErrorIsAnError(t *testing.T) {
	for _, tc := range []struct {
		name        string
		valueStatus int
		stateStatus int
	}{
		{"value read 500", http.StatusInternalServerError, 0},
		{"value read transport failure", -1, 0},
		{"deploy-state 500", http.StatusForbidden, http.StatusInternalServerError},
		{"deploy-state transport failure", http.StatusForbidden, -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := &secretNamesFake{t: t, valueStatus: tc.valueStatus, stateStatus: tc.stateStatus,
				stateBody: namesOnlyState([]string{"API_TOKEN"}, nil, `{"envPreserved":false}`)}
			srv := fake.serve("ab123")
			yamlPath, secretPath := syncFixture(t, "LOCAL_ONLY=v\n")
			secretBefore := readOrNil(t, secretPath)
			cfg, err := deploy.LoadConfig(yamlPath)
			if err != nil {
				t.Fatalf("load config: %v", err)
			}
			svc := deploy.NewService(srv.URL, "tok", "k1", "acc1")
			stderr := captureStderr(t, func() {
				_, _ = syncAppState(diskFiles(), testStatePhase(svc, srv.URL), cfg, yamlPath, "k1", keepYAMLIDs)
			})
			if !strings.Contains(stderr, "Error:") {
				t.Errorf("sync did not report the failed read as an error:\n%s", stderr)
			}
			for _, wrong := range []string{"may not read", "not allowed", "no secret"} {
				if strings.Contains(stderr, wrong) {
					t.Errorf("sync read a failed read as %q:\n%s", wrong, stderr)
				}
			}
			if got := readOrNil(t, secretPath); !bytes.Equal(got, secretBefore) {
				t.Errorf("local secret file changed on a failed read")
			}
		})
	}
}

// TestSyncAppState_ValueReadAllowedMergesAsToday is story 489 criterion
// 4 for the env sync: a credential that can read values gets today's
// merge. Since story 490 the sync's other reads come from one
// deploy-state request (here an older server's 404), never a second.
func TestSyncAppState_ValueReadAllowedMergesAsToday(t *testing.T) {
	fake := &secretNamesFake{t: t, valueStatus: http.StatusOK, values: map[string]string{"API_TOKEN": "server-value", "LOCAL_ONLY": "server-other"}}
	srv := fake.serve("ab123")
	yamlPath, secretPath := syncFixture(t, "LOCAL_ONLY=local-value\n")
	cfg, err := deploy.LoadConfig(yamlPath)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	svc := deploy.NewService(srv.URL, "tok", "k1", "acc1")
	res, err := syncAppState(diskFiles(), testStatePhase(svc, srv.URL), cfg, yamlPath, "k1", keepYAMLIDs)
	if err != nil {
		t.Fatalf("syncAppState: %v", err)
	}
	got, err := deploy.LoadEnvFile(secretPath)
	if err != nil {
		t.Fatalf("load secret file: %v", err)
	}
	if got["API_TOKEN"] != "server-value" || got["LOCAL_ONLY"] != "local-value" {
		t.Errorf("merge = %v, want the server-only key added and the local value kept", got)
	}
	if len(res.secretLocalMissingServerHas) != 1 || res.secretLocalMissingServerHas[0] != "API_TOKEN" {
		t.Errorf("secretLocalMissingServerHas = %v, want [API_TOKEN]", res.secretLocalMissingServerHas)
	}
	if n := fake.count(func(p string) bool { return strings.HasSuffix(p, "/deploy-state") }); n != 1 {
		t.Errorf("deploy-state requested %d times; want 1", n)
	}
}

// TestNoSecretEnvKeysClient is the source half of story 489 criterion
// 1: no non-test Go file builds a request path to secret-env-keys,
// which needs apps.secretEnvKeys.read that a deploy key does not hold.
func TestNoSecretEnvKeysClient(t *testing.T) {
	root := ".."
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			switch info.Name() {
			case ".git", "node_modules", "vendor":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if bytes.Contains(b, []byte("/secret-env-keys")) {
			t.Errorf("%s builds a request path to secret-env-keys", path)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk: %v", err)
	}
}
