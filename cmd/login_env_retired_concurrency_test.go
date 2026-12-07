package cmd

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/runos-official/cli/internal/auth"
	"github.com/runos-official/cli/internal/config"
	"github.com/runos-official/cli/internal/filelock"
	"github.com/runos-official/cli/internal/roidauth"
	"github.com/runos-official/cli/internal/securestore"
	"github.com/spf13/cobra"
)

func TestRetiredCleanupPreservesNewerRoidSignIn(t *testing.T) {
	for _, test := range []struct {
		name                           string
		replaced, saved, duringCatalog bool
	}{
		{name: "credentials written during catalog read", replaced: true, duringCatalog: true},
		{name: "credentials written before config save", replaced: true},
		{name: "replacement config saved", replaced: true, saved: true},
		{name: "retired sign-in removed"},
	} {
		t.Run(test.name, func(t *testing.T) {
			isolateConfigEnv(t)
			const (
				person     = "p_replacement"
				retired    = "synthetic retired refresh"
				refresh    = "synthetic replacement refresh"
				access     = "synthetic replacement access"
				passphrase = "synthetic replacement passphrase"
			)
			t.Setenv(auth.PassphraseEnvVar, passphrase)
			var issuerMu sync.Mutex
			var revoked []string
			issuer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				issuerMu.Lock()
				defer issuerMu.Unlock()
				var request struct {
					Token        string `json:"token"`
					RefreshToken string `json:"refresh_token"`
				}
				if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&request) != nil {
					http.Error(w, "unexpected request", http.StatusBadRequest)
					return
				}
				switch r.URL.Path {
				case "/cli/logout":
					revoked = append(revoked, request.Token)
					respondJSON(w, http.StatusOK, `{"status":"revoked"}`)
				case "/cli/token":
					if request.RefreshToken != refresh || r.Header.Get(roidauth.ProofHeader) == "" ||
						slices.Contains(revoked, refresh) {
						http.Error(w, "replacement refresh refused", http.StatusBadRequest)
						return
					}
					respondJSON(w, http.StatusOK, `{"access_token":"`+access+`","refresh_token":"synthetic successor","expires_in":600}`)
				default:
					http.NotFound(w, r)
				}
			}))
			t.Cleanup(issuer.Close)
			rc := retiredCDN()
			target := rc.Environments[rc.Default]
			target.Auth.Issuer = issuer.URL
			rc.Environments[rc.Default] = target
			stubIssuerConfig(t, rc, nil)

			old := signedInOnBeta()
			old.Roid = &config.RoidSignIn{Issuer: issuer.URL, PersonID: person}
			dir, err := config.Dir()
			if err != nil {
				t.Fatal(err)
			}
			store, err := securestore.NewEncryptedFile(filepath.Join(dir, "roid-credentials.enc"), []byte(passphrase))
			if err != nil {
				t.Fatal(err)
			}
			issuerHash := sha256.Sum256([]byte(issuer.URL))
			base := hex.EncodeToString(issuerHash[:6]) + "." + person
			writePair := func(token string) error {
				unlock, err := filelock.Lock(filepath.Join(dir, "roid.lock"))
				if err != nil {
					return err
				}
				defer unlock()
				key, err := roidauth.NewKey()
				if err != nil {
					return err
				}
				if err := store.Set(base+".refresh", []byte(token)); err != nil {
					return err
				}
				return store.Set(base+".key", key.Seed())
			}
			if err := writePair(retired); err != nil {
				t.Fatal(err)
			}
			if err := old.Save(); err != nil {
				t.Fatal(err)
			}
			if test.duringCatalog {
				fetchCDNConfig = func(time.Duration) (*config.RemoteConfig, error) {
					return rc, writePair(refresh)
				}
			}

			started := make(chan struct{})
			release := make(chan struct{})
			var resume sync.Once
			unblock := func() { resume.Do(func() { close(release) }) }
			defer unblock()
			previous, previousWait := prepareRetiredRoidSignIn, endSignInWait
			endSignInWait = 5 * time.Second
			prepareRetiredRoidSignIn = func(ctx context.Context, cfg *config.Config) (finishRetirement, error) {
				finish, err := previous(ctx, cfg)
				if err != nil {
					return nil, err
				}
				return func(ctx context.Context, updateConfig func(bool) error) error {
					close(started)
					<-release
					return finish(ctx, updateConfig)
				}, nil
			}
			t.Cleanup(func() { prepareRetiredRoidSignIn, endSignInWait = previous, previousWait })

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
			current, err := config.Load()
			if err != nil || current.Env != rc.Default {
				t.Fatalf("retirement did not publish the default environment: %v", err)
			}
			current.DefaultClusterID = "example-cluster"
			if test.replaced && !test.duringCatalog {
				if err := writePair(refresh); err != nil {
					t.Fatal(err)
				}
			}
			if test.saved {
				current.ApplyRoidLogin(issuer.URL, person, "acct-new", "2026-01-01T00:00:00Z")
				current.DefaultClusterID = "example-cluster"
			}
			if err := current.Save(); err != nil {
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
			issuerMu.Lock()
			revokedRetiredOnly := slices.Equal(revoked, []string{retired})
			issuerMu.Unlock()
			if !revokedRetiredOnly {
				t.Errorf("issuer did not receive exactly one revocation for the retired family")
			}
			persisted, err := config.Load()
			if err != nil {
				t.Fatal(err)
			}
			if persisted.DefaultClusterID != current.DefaultClusterID || persisted.AccountID != current.AccountID {
				t.Error("cleanup overwrote other saved settings")
			}
			if !test.replaced {
				if persisted.Roid != nil || old.Roid != nil {
					t.Error("cleanup kept the retired sign-in record")
				}
				for _, item := range []string{base + ".refresh", base + ".key"} {
					if _, err := store.Get(item); !errors.Is(err, securestore.ErrNotFound) {
						t.Errorf("cleanup kept a retired credential: %v", err)
					}
				}
				return
			}
			if persisted.Roid == nil || *persisted.Roid != *current.Roid ||
				old.Roid == nil || *old.Roid != *current.Roid {
				t.Error("cleanup cleared the sign-in while its credential slots held a replacement")
			}
			if !test.saved {
				current.ApplyRoidLogin(issuer.URL, person, "acct-new", "2026-01-01T00:00:00Z")
				if err := current.Save(); err != nil {
					t.Fatal(err)
				}
				persisted, err = config.Load()
				if err != nil || persisted.Roid == nil || *persisted.Roid != *current.Roid ||
					persisted.AccountID != current.AccountID || persisted.DefaultClusterID != current.DefaultClusterID {
					t.Fatalf("replacement config did not survive publication: %v", err)
				}
			}
			session, err := auth.RoidSession(persisted)
			if err != nil {
				t.Fatal(err)
			}
			if token, err := session.Bearer(); err != nil || token != access {
				t.Errorf("the replacement credentials do not refresh: %v", err)
			}
		})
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

func TestRetiredCaptureTimesOutWhileTheSessionLockIsHeld(t *testing.T) {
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
	unlock, err := filelock.Lock(session.LockPath)
	if err != nil {
		t.Fatal(err)
	}
	previous := endSignInWait
	endSignInWait = 40 * time.Millisecond
	t.Cleanup(func() { endSignInWait = previous })

	type result struct {
		moved bool
		err   error
	}
	done := make(chan result, 1)
	cmd := &cobra.Command{}
	var notice safeBuffer
	cmd.SetErr(&notice)
	go func() {
		moved, err := moveOffRetiredEnvironment(cmd, cfg, textSignIn{out: io.Discard})
		done <- result{moved, err}
	}()
	returned := false
	defer func() {
		unlock()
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
		if !got.moved || got.err == nil || !strings.Contains(got.err.Error(), "runos logout") {
			t.Fatalf("retirement returned moved=%v, err=%v", got.moved, got.err)
		}
	case <-time.After(350 * time.Millisecond):
		t.Fatal("capture waited for the held session lock beyond the cleanup budget")
	}
	if !strings.Contains(notice.String(), "retired") {
		t.Error("the retirement notice was not shown")
	}
	saved, err := config.LoadLocal()
	if err != nil || saved.Env != "prod" || saved.Roid == nil || *saved.Roid != *cfg.Roid {
		t.Fatalf("the sign-in record was lost after the timeout: %v", err)
	}
	after, err := os.ReadFile(storePath)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("the credentials changed during the timeout: %v", err)
	}
}
