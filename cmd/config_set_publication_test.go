package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/runos-official/cli/internal/auth"
	"github.com/runos-official/cli/internal/config"
	"github.com/runos-official/cli/internal/roidauth"
	"github.com/runos-official/cli/internal/securestore"
	"github.com/spf13/cobra"
)

func TestConfigSetWaitsForSignInPublicationAcrossProcesses(t *testing.T) {
	settings := map[string]func(string) string{
		"cid":         func(string) string { return "nextcluster" },
		"console-url": func(string) string { return "https://console.example.com" },
		"api-url":     func(issuer string) string { return issuer + "/api" },
		"auth-issuer": func(string) string { return "https://id.other.example.com" },
	}
	if !slices.Equal(slices.Sorted(maps.Keys(settings)), slices.Sorted(slices.Values(configSettableKeys))) {
		t.Fatal("every accepted setter needs a publication regression")
	}
	for key, value := range settings {
		t.Run(key, func(t *testing.T) { testConfigSetDuringPublication(t, key, value) })
	}
	t.Run("equivalent issuer", func(t *testing.T) {
		testConfigSetDuringPublication(t, "auth-issuer", func(issuer string) string { return issuer + "/" })
	})
}

func testConfigSetDuringPublication(t *testing.T, key string, setting func(string) string) {
	t.Helper()
	isolateConfigEnv(t)
	t.Setenv("RUNOS_CONFIG_DIR", t.TempDir())
	t.Setenv(auth.PassphraseEnvVar, "synthetic settings test passphrase")
	issuer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/device/authorize":
			respondJSON(w, http.StatusOK, `{"device_code":"example","user_code":"example","expires_in":600,"interval":5}`)
		case "/device/token":
			respondJSON(w, http.StatusOK, `{"access_token":"example access","refresh_token":"example replacement","expires_in":600}`)
		case "/v1/me":
			// The recorded person signs in again: the subject is the lock, not the person.
			respondJSON(w, http.StatusOK, `{"person_id":"p_previous"}`)
		case "/user/accounts":
			respondJSON(w, http.StatusOK, `{"accounts":[{"aid":"acct-replacement"}]}`)
		case "/cli/logout":
			respondJSON(w, http.StatusOK, `{"status":"revoked"}`)
		case "/cli/token":
			var in struct {
				GrantType string `json:"grant_type"`
				Refresh   string `json:"refresh_token"`
			}
			if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&in) != nil ||
				in.GrantType != "refresh_token" || in.Refresh != "example replacement" || r.Header.Get(roidauth.ProofHeader) == "" {
				http.Error(w, "replacement refresh refused", http.StatusBadRequest)
				return
			}
			respondJSON(w, http.StatusOK, `{"access_token":"example refreshed","refresh_token":"example successor","expires_in":600}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(issuer.Close)
	cfg := &config.Config{AuthIssuer: issuer.URL}
	cfg.ApplyEnvironment("example", "https://old-console.example.com", issuer.URL)
	cfg.ApplyRoidLogin(issuer.URL, "p_previous", "acct-previous", "2026-01-01T00:00:00Z")
	storeRoidTestPair(t, issuer.URL, cfg.Roid.PersonID, "example previous refresh")
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	fresh := cfg.Clone()
	fresh.Roid = nil
	session, err := auth.RoidSession(&fresh)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	entered, release := make(chan struct{}), make(chan struct{})
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	session.Client.Sleep = func(time.Duration) {}
	session.Store = &pausedPublicationStore{Store: session.Store, entered: entered, release: release, ctx: ctx}
	loggedIn := make(chan error, 1)
	go func() {
		cmd := &cobra.Command{}
		cmd.SetContext(ctx)
		loggedIn <- roidLoginReporting(cmd, cfg, roidauth.Discovery{}, textSignIn{out: io.Discard}, false, false, signInOptions{})
	}()
	select {
	case <-entered:
	case err := <-loggedIn:
		t.Fatalf("publication did not reach the credential write: %v", err)
	case <-ctx.Done():
		t.Fatal("publication did not take the config lock")
	}

	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	value := setting(issuer.URL)
	child := exec.CommandContext(ctx, exe, "-test.run=^TestQueuedConfigSetProcess$", "--", key, value)
	// Manifest loading at process startup must not refresh the sign-in under test.
	child.Env = append(os.Environ(), "RUNOS_TEST_QUEUED_CONFIG_SET=1", "RUNOS_API_KEY=synthetic-bootstrap-key")
	out, err := child.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	child.Stderr = &stderr
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if child.ProcessState == nil {
			_ = child.Process.Kill()
			_ = child.Wait()
		}
	})
	var marker string
	if _, err := fmt.Fscan(out, &marker); err != nil || marker != "queued" {
		_ = child.Wait()
		t.Fatalf("setter did not wait for publication: %q, %v\n%s", marker, err, stderr.String())
	}
	close(release)
	_, _ = io.Copy(io.Discard, out)
	if err := child.Wait(); err != nil {
		t.Fatalf("setter failed: %v\n%s", err, stderr.String())
	}
	select {
	case err := <-loggedIn:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("sign-in did not finish")
	}
	got, err := config.LoadLocal()
	if err != nil {
		t.Fatal(err)
	}
	savedSetting := map[string]string{"cid": got.DefaultClusterID, "console-url": got.ConsoleURL, "api-url": got.ConductorURL, "auth-issuer": got.AuthIssuer}
	movedIssuer := key == "auth-issuer" && value != issuer.URL+"/"
	if key == "auth-issuer" && !movedIssuer {
		value = issuer.URL
	}
	if savedSetting[key] != value {
		t.Errorf("setting %s = %q, want %q", key, savedSetting[key], value)
	}
	if got.AccountID != "acct-replacement" || got.Roid == nil || got.Roid.PersonID != "p_previous" || got.Roid.Generation == "" {
		t.Fatal("the setter restored the previous sign-in or account")
	}
	if key == "api-url" && got.GetEnv() != config.EnvCustom {
		t.Error("the API URL change kept the previous environment label")
	}
	if movedIssuer {
		if got.HasRoidSignIn() {
			t.Fatal("the sign-in of the previous issuer is still the active one")
		}
		return
	}
	reader, err := auth.RoidSession(got)
	if err != nil {
		t.Fatal(err)
	}
	if token, err := reader.Bearer(); err != nil || token != "example refreshed" {
		t.Fatalf("the replacement could not refresh: %v", err)
	}
}

type pausedPublicationStore struct {
	securestore.Store
	entered chan struct{}
	release <-chan struct{}
	ctx     context.Context
}

func (s *pausedPublicationStore) Set(item string, secret []byte) error {
	if s.entered != nil {
		close(s.entered)
		s.entered = nil
		select {
		case <-s.release:
		case <-s.ctx.Done():
			return s.ctx.Err()
		}
	}
	return s.Store.Set(item, secret)
}

func TestQueuedConfigSetProcess(t *testing.T) {
	if os.Getenv("RUNOS_TEST_QUEUED_CONFIG_SET") != "1" {
		return
	}
	if len(os.Args) != 5 || os.Args[2] != "--" {
		t.Fatal("missing config set arguments")
	}
	// Report only after the real handler is waiting inside the file lock.
	go func() {
		stacks := make([]byte, 64<<10)
		deadline := time.Now().Add(3 * time.Second)
		for {
			n := runtime.Stack(stacks, true)
			for _, stack := range bytes.Split(stacks[:n], []byte("\n\n")) {
				if bytes.Contains(stack, []byte("filelock.lock(")) &&
					bytes.Contains(stack, []byte("runConfigSet(")) {
					fmt.Println("queued")
					return
				}
			}
			if time.Now().After(deadline) {
				fmt.Fprintln(os.Stderr, string(stacks[:n]))
				os.Exit(1)
			}
			time.Sleep(time.Millisecond)
		}
	}()
	if err := runConfigSet(&cobra.Command{}, os.Args[3:]); err != nil {
		t.Fatal(err)
	}
}
