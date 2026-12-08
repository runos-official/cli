package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/runos-official/cli/internal/auth"
	"github.com/runos-official/cli/internal/cache"
	"github.com/runos-official/cli/internal/config"
	"github.com/runos-official/cli/internal/filelock"
)

func TestRetiredLoginProcessHonorsCleanupDeadlineWithBothLocksHeld(t *testing.T) {
	for _, warmCache := range []bool{false, true} {
		name := "cold manifest cache"
		if warmCache {
			name = "warm manifest cache"
		}
		t.Run(name, func(t *testing.T) {
			binary, cfg, storePath, issuerCalls := retiredLoginProcessFixture(t, "")
			dir := filepath.Dir(storePath)
			if warmCache {
				for file, content := range map[string]string{
					manifestFileName:   `{"version":"1.0.0","commands":[{"command":"clusters/list"}]}`,
					"manifest.account": cfg.AccountID,
				} {
					if err := os.WriteFile(filepath.Join(dir, file), []byte(content), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				if err := cache.NewManager(dir).Set("manifest_version_check", "1.0.0", time.Hour); err != nil {
					t.Fatal(err)
				}
			}
			configPath := filepath.Join(dir, "config.json")
			assertUnchanged := captureRetiredLoginFiles(t, configPath, storePath)
			for _, path := range []string{filepath.Join(dir, "roid.lock"), configPath + ".lock"} {
				unlock, err := filelock.Lock(path)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(unlock)
			}

			message := runRetiredLoginProcess(t, binary, endSignInWait+time.Second)
			if !strings.Contains(message, "Run 'runos login' again to retry") || strings.Contains(message, "runos logout") {
				t.Errorf("login gave the wrong recovery instruction: %s", message)
			}
			assertUnchanged()
			if got := issuerCalls.Load(); got != 0 {
				t.Errorf("login contacted the issuer %d times before handling lock contention", got)
			}
		})
	}
}

func TestRetiredLoginProcessRecoversFromPersistentGenerationMismatch(t *testing.T) {
	binary, _, storePath, issuerCalls := retiredLoginProcessFixture(t, strings.Repeat("0", 64))
	dir := filepath.Dir(storePath)
	assertUnchanged := captureRetiredLoginFiles(t, filepath.Join(dir, "config.json"), storePath)
	message := runRetiredLoginProcess(t, binary, endSignInWait+time.Second)
	if !strings.Contains(message, "Run 'runos logout', then 'runos login'") {
		t.Fatalf("login gave no working recovery instruction: %s", message)
	}
	assertUnchanged()
	if got := issuerCalls.Load(); got != 0 {
		t.Fatalf("login contacted the issuer %d times before handling the mismatch", got)
	}

	ctx, cancel := context.WithTimeout(context.Background(), endSignInWait+time.Second)
	defer cancel()
	logout := exec.CommandContext(ctx, binary, "logout", "--socket", filepath.Join(dir, "missing.sock"))
	if out, err := logout.CombinedOutput(); err != nil {
		t.Fatalf("logout recovery failed: %v\n%s", err, out)
	}
	got, err := config.LoadLocal()
	if err != nil || got.Roid != nil || got.HasRoidSignIn() {
		t.Fatalf("logout did not clear the mismatched sign-in: %v", err)
	}
	if got := issuerCalls.Load(); got != 1 {
		t.Errorf("recovery made %d issuer calls, want one revocation", got)
	}
}

func retiredLoginProcessFixture(t *testing.T, generation string) (string, *config.Config, string, *atomic.Int32) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the CLI process fixture requires a headless file-backed credential store")
	}
	binary := cursorGuardBinary(t)
	isolateConfigEnv(t)
	// The release binary must use only the temporary encrypted file. Hiding
	// security and secret-tool keeps it off the host's credential store.
	t.Setenv("PATH", t.TempDir())
	t.Setenv("RUNOS_CONFIG_DIR", t.TempDir())
	t.Setenv(auth.PassphraseEnvVar, "synthetic retired login passphrase")
	for _, key := range []string{auth.APIKeyEnvVar, auth.AccountIDEnvVar} {
		if err := os.Unsetenv(key); err != nil {
			t.Fatal(err)
		}
	}
	var calls atomic.Int32
	issuer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method == http.MethodPost && r.URL.Path == "/cli/logout" {
			var in struct{ Token string }
			if json.NewDecoder(r.Body).Decode(&in) == nil && in.Token == "synthetic retired refresh" {
				respondJSON(w, http.StatusOK, `{"status":"revoked"}`)
				return
			}
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(issuer.Close)
	for _, key := range []string{"HTTP_PROXY", "HTTPS_PROXY"} {
		t.Setenv(key, issuer.URL)
	}
	for _, key := range []string{"NO_PROXY", "no_proxy"} {
		t.Setenv(key, "")
	}
	cfg := &config.Config{AuthIssuer: issuer.URL}
	cfg.ApplyEnvironment(retiredEnvironment, issuer.URL, issuer.URL)
	cfg.ApplyRoidLogin(issuer.URL, "p_retired", "acct-example", "2026-01-01T00:00:00Z")
	cfg.Roid.Generation = generation
	storePath := storeRoidTestPair(t, issuer.URL, cfg.Roid.PersonID, "synthetic retired refresh")
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	return binary, cfg, storePath, &calls
}

func runRetiredLoginProcess(t *testing.T, binary string, timeout time.Duration) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, "login", "--json", "--no-browser")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if ctx.Err() != nil {
		t.Fatalf("login exceeded its cleanup budget: %v, stdout %q, stderr %q", ctx.Err(), out, &stderr)
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 {
		t.Fatalf("login returned %v, want exit 1, stdout %q, stderr %q", err, out, &stderr)
	}
	var event signInEvent
	if err := json.Unmarshal(out, &event); err != nil || event.Event != "error" {
		t.Fatalf("login did not emit a JSON error event: %q, %v", out, err)
	}
	return event.Message
}

func captureRetiredLoginFiles(t *testing.T, paths ...string) func() {
	t.Helper()
	read := func(path string) []byte {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	before := make(map[string][]byte, len(paths))
	for _, path := range paths {
		before[path] = read(path)
	}
	return func() {
		t.Helper()
		for path, data := range before {
			if !bytes.Equal(data, read(path)) {
				t.Errorf("login changed %s before recovery", filepath.Base(path))
			}
		}
	}
}
