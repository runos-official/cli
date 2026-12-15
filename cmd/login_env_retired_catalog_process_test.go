package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/runos-official/cli/internal/auth"
	"github.com/runos-official/cli/internal/config"
	"github.com/runos-official/cli/internal/filelock"
)

const retiredCatalogFixtureDir = "RUNOS_TEST_RETIRED_CATALOG_DIR"

func TestRetiredLoginProcessSharesDeadlineWithDelayedCatalog(t *testing.T) {
	for _, tc := range []struct {
		name               string
		unlabeled, stalled bool
	}{
		{name: "unlabeled with both locks held", unlabeled: true},
		{name: "beta with the config lock held"},
		{name: "catalog exhausts the deadline", stalled: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			isolateConfigEnv(t)
			dir := t.TempDir()
			t.Setenv("RUNOS_CONFIG_DIR", dir)
			t.Setenv(auth.PassphraseEnvVar, "synthetic catalog deadline passphrase")
			cfg := signedInOnBeta()
			if tc.unlabeled {
				cfg.Env, cfg.EnvAPIURL = "", ""
			}
			cfg.AuthIssuer = cfg.Roid.Issuer
			storePath := storeRoidTestPair(t, cfg.Roid.Issuer, cfg.Roid.PersonID, "synthetic catalog refresh")
			if err := cfg.Save(); err != nil {
				t.Fatal(err)
			}
			configPath := filepath.Join(dir, "config.json")
			unchanged := captureRetiredLoginFiles(t, configPath, storePath)
			paths := []string{configPath + ".lock"}
			if tc.unlabeled {
				paths = append([]string{filepath.Join(dir, "roid.lock")}, paths...)
			}
			if tc.stalled {
				paths = nil
			}
			for _, path := range paths {
				unlock, err := filelock.Lock(path)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(unlock)
			}
			exe, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), endSignInWait+time.Second)
			defer cancel()
			child := exec.CommandContext(ctx, exe, "-test.run=^TestDelayedRetiredCatalogProcess$")
			// The command under test runs after the subprocess installs the catalog fixture.
			child.Env = append(os.Environ(), "RUNOS_CONFIG_DIR="+t.TempDir(), retiredCatalogFixtureDir+"="+dir)
			if tc.stalled {
				child.Env = append(child.Env, "RUNOS_TEST_RETIRED_CATALOG_STALL=1")
			}
			var stderr bytes.Buffer
			child.Stderr = &stderr
			out, err := child.Output()
			unchanged()
			if ctx.Err() != nil {
				t.Fatalf("login exceeded the shared deadline: %v, stdout %q, stderr %q", ctx.Err(), out, &stderr)
			}
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 1 {
				t.Fatalf("login returned %v, want exit 1, stdout %q, stderr %q", err, out, &stderr)
			}
			var event signInEvent
			if err := json.Unmarshal(out, &event); err != nil || event.Event != "error" ||
				!strings.Contains(event.Message, "Run 'runos login' again to retry") || strings.Contains(event.Message, "runos logout") {
				t.Fatalf("login gave the wrong recovery result: %q, %v", out, err)
			}
			if !tc.unlabeled && !strings.Contains(stderr.String(), "delayed catalog read") {
				t.Fatal("the labeled case did not exercise the catalog wait before the config lock")
			}
		})
	}
}

func TestDelayedRetiredCatalogProcess(t *testing.T) {
	dir := os.Getenv(retiredCatalogFixtureDir)
	if dir == "" {
		return
	}
	t.Setenv("RUNOS_CONFIG_DIR", dir)
	for _, key := range []string{auth.APIKeyEnvVar, auth.AccountIDEnvVar} {
		if err := os.Unsetenv(key); err != nil {
			t.Fatal(err)
		}
	}
	fetchCDNConfig = func(ctx context.Context) (*config.RemoteConfig, error) {
		_, _ = os.Stderr.WriteString("delayed catalog read\n")
		delay := 1500 * time.Millisecond
		if os.Getenv("RUNOS_TEST_RETIRED_CATALOG_STALL") == "1" {
			delay = 5 * time.Second
		}
		select {
		case <-time.After(delay):
			return retiredCDN(), nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	os.Args = []string{"runos", "login", "--json", "--no-browser"}
	Execute()
}
