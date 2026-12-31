package cmd

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/runos-official/cli/internal/auth"
	"github.com/runos-official/cli/internal/config"
	"github.com/runos-official/cli/internal/roidauth"
	"github.com/spf13/cobra"
)

func TestCatalogTimeoutLetsLoginReachTheConfiguredIssuer(t *testing.T) {
	for _, tc := range []struct {
		name, env, console, api string
	}{
		{"explicit custom HTTPS", config.EnvCustom, "https://private-console.example.test", "https://private-api.example.test"},
		{"unlabeled current HTTPS", "", "https://console.example.com", "https://api.example.com"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			isolateConfigEnv(t)
			dir := t.TempDir()
			t.Setenv("RUNOS_CONFIG_DIR", dir)
			t.Setenv(auth.PassphraseEnvVar, "synthetic catalog fallback passphrase")
			var issuerCalls atomic.Int32
			issuer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				issuerCalls.Add(1)
				if r.Method == http.MethodGet && r.URL.Path == roidauth.DiscoveryPath {
					base := "http://" + r.Host
					respondJSON(w, http.StatusOK, `{"issuer":"`+base+`","device_authorization_endpoint":"`+base+`/device/authorize"}`)
					return
				}
				if r.Method != http.MethodPost || r.URL.Path != "/device/authorize" {
					t.Errorf("unexpected issuer call: %s %s", r.Method, r.URL.Path)
					http.NotFound(w, r)
					return
				}
				respondJSON(w, http.StatusServiceUnavailable, `{"error":"temporarily_unavailable","error_description":"configured issuer reached"}`)
			}))
			t.Cleanup(issuer.Close)
			cfg := &config.Config{AuthIssuer: issuer.URL}
			cfg.ApplyEnvironment(tc.env, tc.console, tc.api)
			cfg.ApplyRoidLogin(issuer.URL, "p_example", "acct-example", "2026-01-01T00:00:00Z")
			storePath := storeRoidTestPair(t, issuer.URL, cfg.Roid.PersonID, "synthetic existing refresh")
			if err := cfg.Save(); err != nil {
				t.Fatal(err)
			}
			// Open the existing store before measuring the retirement budget.
			if _, err := recordedRoidSession(cfg); err != nil {
				t.Fatal(err)
			}
			unchanged := captureRetiredLoginFiles(t, filepath.Join(dir, "config.json"), storePath)
			catalogCalls := 0
			stubRetirementCatalogWait(t, func(ctx context.Context) (*config.RemoteConfig, error) {
				catalogCalls++
				return nil, ctx.Err()
			})
			cmd := &cobra.Command{}
			cmd.SetErr(io.Discard)
			err := interactiveLoginReporting(cmd, textSignIn{out: io.Discard}, false, false)
			var issuerErr *roidauth.Error
			if !errors.As(err, &issuerErr) || issuerErr.Description != "configured issuer reached" {
				t.Errorf("login did not reach the configured issuer: %v", err)
			}
			// The issuer is asked for its discovery document, then to start the sign-in.
			if catalogCalls != 1 || issuerCalls.Load() != 2 {
				t.Errorf("calls = %d catalog, %d issuer, want one and two", catalogCalls, issuerCalls.Load())
			}
			unchanged()
		})
	}
}

func TestRetirementCatalogWaitPreservesParentCancellation(t *testing.T) {
	isolateConfigEnv(t)
	cfg := &config.Config{AuthIssuer: refreshIssuer}
	cfg.ApplyEnvironment(config.EnvCustom, "https://console.example.test", "https://api.example.test")
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	parent, cancel := context.WithCancel(context.Background())
	defer cancel()
	previous := fetchCDNConfig
	fetchCDNConfig = func(ctx context.Context) (*config.RemoteConfig, error) {
		cancel()
		return nil, ctx.Err()
	}
	resetCDNConfigCache()
	t.Cleanup(func() { fetchCDNConfig = previous; resetCDNConfigCache() })
	cmd := &cobra.Command{}
	cmd.SetContext(parent)
	moved, err := moveOffRetiredEnvironment(cmd, cfg, textSignIn{out: io.Discard})
	if moved || !errors.Is(err, context.Canceled) {
		t.Fatalf("retirement returned moved=%v, err=%v, want caller cancellation", moved, err)
	}
}

func TestRetirementCatalogMatchAtDeadlineStillRequiresRetry(t *testing.T) {
	isolateConfigEnv(t)
	cfg := &config.Config{ConsoleURL: betaConsole, ConductorURL: betaAPI, AuthIssuer: refreshIssuer}
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	dir, err := config.Dir()
	if err != nil {
		t.Fatal(err)
	}
	unchanged := captureRetiredLoginFiles(t, filepath.Join(dir, "config.json"))
	stubRetirementCatalogWait(t, func(context.Context) (*config.RemoteConfig, error) {
		return retiredCDN(), nil
	})
	moved, err := moveOffRetiredEnvironment(&cobra.Command{}, cfg, textSignIn{out: io.Discard})
	if moved || !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("retirement returned moved=%v, err=%v, want a bounded retry", moved, err)
	}
	unchanged()
}

func stubRetirementCatalogWait(t *testing.T, reply func(context.Context) (*config.RemoteConfig, error)) {
	t.Helper()
	previous, wait := fetchCDNConfig, endSignInWait
	endSignInWait = 150 * time.Millisecond
	fetchCDNConfig = func(ctx context.Context) (*config.RemoteConfig, error) {
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > endSignInWait {
			t.Error("catalog did not receive the retirement deadline")
		}
		select {
		case <-ctx.Done():
			if !errors.Is(ctx.Err(), context.DeadlineExceeded) {
				t.Errorf("catalog context returned %v, want retirement deadline", ctx.Err())
			}
		case <-time.After(time.Second):
			t.Error("catalog wait exceeded the retirement budget")
		}
		return reply(ctx)
	}
	resetCDNConfigCache()
	t.Cleanup(func() {
		fetchCDNConfig, endSignInWait = previous, wait
		resetCDNConfigCache()
	})
}
