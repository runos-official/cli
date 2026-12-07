package cmd

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/runos-official/cli/internal/auth"
	"github.com/runos-official/cli/internal/config"
	"github.com/runos-official/cli/internal/roidauth"
	"github.com/runos-official/cli/internal/securestore"
	"github.com/spf13/cobra"
)

func TestRetiredCleanupPreservesNewerRoidSignIn(t *testing.T) {
	isolateConfigEnv(t)
	const (
		person     = "p_replacement"
		refresh    = "synthetic replacement refresh"
		access     = "synthetic replacement access"
		passphrase = "synthetic replacement passphrase"
	)
	t.Setenv(auth.PassphraseEnvVar, passphrase)
	issuer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			RefreshToken string `json:"refresh_token"`
		}
		if r.Method != http.MethodPost || r.URL.Path != "/cli/token" ||
			json.NewDecoder(r.Body).Decode(&request) != nil || request.RefreshToken != refresh ||
			r.Header.Get(roidauth.ProofHeader) == "" {
			http.Error(w, "unexpected synthetic refresh request", http.StatusBadRequest)
			return
		}
		respondJSON(w, http.StatusOK, `{"access_token":"`+access+`","refresh_token":"synthetic successor","expires_in":600}`)
	}))
	t.Cleanup(issuer.Close)
	rc := retiredCDN()
	target := rc.Environments[rc.Default]
	target.Auth.Issuer = issuer.URL
	rc.Environments[rc.Default] = target
	stubIssuerConfig(t, rc, nil)

	started := make(chan struct{})
	release := make(chan struct{})
	var resume sync.Once
	unblock := func() { resume.Do(func() { close(release) }) }
	defer unblock()
	previous, previousWait := endStoredRoidSignIn, endSignInWait
	endSignInWait = 15 * time.Second
	endStoredRoidSignIn = func(*config.Config) error {
		close(started)
		<-release
		return nil
	}
	t.Cleanup(func() { endStoredRoidSignIn, endSignInWait = previous, previousWait })

	old := signedInOnBeta()
	if err := old.Save(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		cmd := &cobra.Command{}
		cmd.SetErr(io.Discard)
		_, err := moveOffRetiredEnvironment(cmd, old, textSignIn{out: io.Discard})
		done <- err
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("retired cleanup did not start")
	}

	newer, err := config.Load()
	if err != nil || newer.Env != rc.Default {
		t.Fatalf("retirement did not publish the default environment: %v", err)
	}
	dir, err := config.Dir()
	if err != nil {
		t.Fatal(err)
	}
	store, err := securestore.NewEncryptedFile(filepath.Join(dir, "roid-credentials.enc"), []byte(passphrase))
	if err != nil {
		t.Fatal(err)
	}
	key, err := roidauth.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	issuerHash := sha256.Sum256([]byte(issuer.URL))
	base := hex.EncodeToString(issuerHash[:6]) + "." + person
	if err := store.Set(base+".refresh", []byte(refresh)); err != nil {
		t.Fatal(err)
	}
	if err := store.Set(base+".key", key.Seed()); err != nil {
		t.Fatal(err)
	}
	newer.ApplyRoidLogin(issuer.URL, person, "abcde", "2026-01-01T00:00:00Z")
	newer.DefaultClusterID = "example-cluster"
	if err := newer.Save(); err != nil {
		t.Fatal(err)
	}

	unblock()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("retired cleanup did not finish")
	}
	persisted, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if persisted.Roid == nil || *persisted.Roid != *newer.Roid ||
		persisted.AccountID != newer.AccountID || persisted.DefaultClusterID != newer.DefaultClusterID {
		t.Fatal("retired cleanup overwrote the newer sign-in or account context")
	}
	if old.Roid == nil || *old.Roid != *newer.Roid {
		t.Fatal("the command kept a stale in-memory config")
	}
	session, err := auth.RoidSession(persisted)
	if err != nil {
		t.Fatal(err)
	}
	if token, err := session.Bearer(); err != nil || token != access {
		t.Fatalf("the replacement credentials do not refresh: %v", err)
	}
}

func TestRetirementPreservesSignInSavedDuringCatalogRead(t *testing.T) {
	isolateConfigEnv(t)
	ended := stubEndedSignIns(t)
	old := signedInOnBeta()
	if err := old.Save(); err != nil {
		t.Fatal(err)
	}
	rc := retiredCDN()
	newer := &config.Config{}
	target := rc.Environments[rc.Default]
	newer.ApplyEnvironment(rc.Default, target.Domains.Console, target.Domains.APIURL())
	newer.ApplyRoidLogin(target.Auth.Issuer, "p_replacement", "abcde", "2026-01-01T00:00:00Z")
	previous := fetchCDNConfig
	fetchCDNConfig = func(time.Duration) (*config.RemoteConfig, error) {
		return rc, newer.Save()
	}
	resetCDNConfigCache()
	t.Cleanup(func() { fetchCDNConfig = previous; resetCDNConfigCache() })

	cmd := &cobra.Command{}
	cmd.SetErr(io.Discard)
	moved, err := moveOffRetiredEnvironment(cmd, old, textSignIn{out: io.Discard})
	if moved || err != nil || *ended != 0 {
		t.Errorf("stale config started retired cleanup: moved=%v, calls=%d, err=%v", moved, *ended, err)
	}
	current, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if current.Roid == nil || *current.Roid != *newer.Roid || current.AccountID != newer.AccountID {
		t.Fatal("the retirement overwrote a sign-in saved during the catalog read")
	}
}
