package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/runos-official/cli/internal/auth"
	"github.com/runos-official/cli/internal/config"
	"github.com/runos-official/cli/internal/filelock"
	"github.com/runos-official/cli/internal/roidauth"
	"github.com/spf13/cobra"
)

func TestRetiredCleanupPreservesCredentialsWhenFinalConfigLockTimesOut(t *testing.T) {
	testRetiredCleanupBudget(t, true)
}

func TestRetiredCleanupCancelsAStalledRevocation(t *testing.T) {
	testRetiredCleanupBudget(t, false)
}

func testRetiredCleanupBudget(t *testing.T, holdConfig bool) {
	t.Helper()
	isolateConfigEnv(t)
	t.Setenv("RUNOS_CONFIG_DIR", t.TempDir())
	t.Setenv(auth.PassphraseEnvVar, "synthetic retirement passphrase")
	stubIssuerConfig(t, retiredCDN(), nil)
	started, reply := make(chan struct{}), make(chan struct{})
	canceled := make(chan struct{})
	var releaseReply sync.Once
	respond := func() { releaseReply.Do(func() { close(reply) }) }
	issuer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/cli/logout" {
			http.NotFound(w, r)
			return
		}
		var in struct{ Token string }
		if json.NewDecoder(r.Body).Decode(&in) != nil || in.Token != "synthetic retired refresh" {
			http.Error(w, "retired family required", http.StatusBadRequest)
			return
		}
		close(started)
		select {
		case <-reply:
			respondJSON(w, http.StatusOK, `{"status":"revoked"}`)
		case <-r.Context().Done():
			close(canceled)
		}
	}))
	t.Cleanup(issuer.Close)
	defer respond()
	cfg := signedInOnBeta()
	cfg.Roid.Issuer = issuer.URL
	storePath := storeRoidTestPair(t, issuer.URL, cfg.Roid.PersonID, "synthetic retired refresh")
	before, err := os.ReadFile(storePath)
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	// Exercise the final wait independently of the cost of deriving the file key.
	if _, err := recordedRoidSession(cfg); err != nil {
		t.Fatal(err)
	}
	previous := endSignInWait
	endSignInWait = time.Second
	t.Cleanup(func() { endSignInWait = previous })
	cmd := &cobra.Command{}
	cmd.SetErr(io.Discard)
	done := make(chan error, 1)
	go func() {
		_, err := moveOffRetiredEnvironment(cmd, cfg, textSignIn{out: io.Discard})
		done <- err
	}()
	select {
	case <-started:
	case err := <-done:
		t.Fatalf("retirement did not revoke: %v", err)
	case <-time.After(2 * time.Second):
		t.Fatal("retirement did not reach the issuer")
	}
	if holdConfig {
		unlock, err := filelock.Lock(filepath.Join(filepath.Dir(storePath), "config.json.lock"))
		if err != nil {
			t.Fatal(err)
		}
		defer unlock()
		respond()
	}
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "Run 'runos login' again to retry") || strings.Contains(err.Error(), "runos logout") {
			t.Fatalf("retirement returned %v, want a retryable cleanup result", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("retirement waited past its cleanup deadline")
	}
	if !holdConfig {
		select {
		case <-canceled:
		case <-time.After(time.Second):
			t.Fatal("the issuer did not observe cancellation of the old revocation")
		}
	}
	persisted, err := config.LoadLocal()
	if err != nil {
		t.Fatal(err)
	}
	if persisted.Env != "prod" || persisted.Roid == nil || persisted.Roid.Issuer != issuer.URL {
		t.Fatal("retirement lost the record it needs to retry cleanup")
	}
	after, err := os.ReadFile(storePath)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("retirement changed the credentials it needs for a retry: %v", err)
	}
}

func TestRetiredCaptureTimesOutWhileTheSessionLockIsHeld(t *testing.T) {
	testRetiredLockBudget(t, false, true, false)
}

func TestRetiredMoveTimesOutWhilePublicationHoldsBothLocks(t *testing.T) {
	testRetiredLockBudget(t, true, true, false)
}

func TestRetiredMoveTimesOutWhileTheConfigLockIsHeld(t *testing.T) {
	testRetiredLockBudget(t, true, false, false)
}

func TestRetiredMismatchTimesOutWhileTheCurrentRecordIsLocked(t *testing.T) {
	testRetiredLockBudget(t, true, false, true)
}

func testRetiredLockBudget(t *testing.T, holdConfig, holdSession, mismatch bool) {
	t.Helper()
	isolateConfigEnv(t)
	t.Setenv("RUNOS_CONFIG_DIR", t.TempDir())
	t.Setenv(auth.PassphraseEnvVar, "synthetic retirement test passphrase")
	stubIssuerConfig(t, retiredCDN(), nil)
	cfg := signedInOnBeta()
	issuer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(issuer.Close)
	cfg.Roid.Issuer = issuer.URL
	if mismatch {
		cfg.Roid.Generation = strings.Repeat("0", 64)
	}
	storePath := storeRoidTestPair(t, cfg.Roid.Issuer, cfg.Roid.PersonID, "synthetic retired refresh")
	before, err := os.ReadFile(storePath)
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	session, err := recordedRoidSession(cfg)
	if err != nil {
		t.Fatal(err)
	}
	var unlocks []func()
	defer func() {
		for i := len(unlocks) - 1; i >= 0; i-- {
			unlocks[i]()
		}
	}()
	hold := func(path string) {
		unlock, err := filelock.Lock(path)
		if err != nil {
			t.Fatal(err)
		}
		unlocks = append(unlocks, unlock)
	}
	if holdSession {
		hold(session.LockPath)
	}
	if holdConfig {
		hold(filepath.Join(filepath.Dir(storePath), "config.json.lock"))
	}
	configPath := filepath.Join(filepath.Dir(storePath), "config.json")
	configBefore, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	previous := endSignInWait
	endSignInWait = 150 * time.Millisecond
	t.Cleanup(func() { endSignInWait = previous })
	var captured chan bool
	if !holdSession {
		endSignInWait = time.Second
		captured = make(chan bool, 1)
		prepare := prepareRetiredRoidSignIn
		prepareRetiredRoidSignIn = func(ctx context.Context, cfg *config.Config) (finishRetirement, error) {
			finish, err := prepare(ctx, cfg)
			if mismatch {
				captured <- errors.Is(err, roidauth.ErrCredentialGenerationMismatch)
			} else {
				captured <- finish != nil && err == nil
			}
			return finish, err
		}
		t.Cleanup(func() { prepareRetiredRoidSignIn = prepare })
	}

	type result struct {
		moved bool
		err   error
	}
	done := make(chan result, 1)
	cmd := &cobra.Command{}
	cmd.SetErr(io.Discard)
	go func() {
		moved, err := moveOffRetiredEnvironment(cmd, cfg, textSignIn{out: io.Discard})
		done <- result{moved, err}
	}()
	returned := false
	defer func() {
		for i := len(unlocks) - 1; i >= 0; i-- {
			unlocks[i]()
		}
		unlocks = nil
		if !returned {
			select {
			case <-done:
			case <-time.After(2 * time.Second):
				t.Error("retirement still blocked after releasing the test lock")
			}
		}
	}()
	select {
	case got := <-done:
		returned = true
		if got.moved || got.err == nil || !strings.Contains(got.err.Error(), "retry") || strings.Contains(got.err.Error(), "runos logout") {
			t.Fatalf("retirement returned moved=%v, err=%v", got.moved, got.err)
		}
	case <-time.After(endSignInWait + 400*time.Millisecond):
		t.Fatal("the retired-environment command waited past its cleanup budget")
	}
	if captured != nil {
		select {
		case ok := <-captured:
			if !ok {
				t.Fatal("credential capture did not give the expected result before the config lock wait")
			}
		default:
			t.Fatal("credential capture did not finish before the command returned")
		}
	}
	configAfter, err := os.ReadFile(configPath)
	if err != nil || !bytes.Equal(configBefore, configAfter) {
		t.Fatalf("the config changed during the timeout: %v", err)
	}
	after, err := os.ReadFile(storePath)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("the credentials changed during the timeout: %v", err)
	}
}
