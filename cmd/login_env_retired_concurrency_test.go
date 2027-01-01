package cmd

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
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
		name                                           string
		replaced, saved, duringCatalog, slowRevocation bool
	}{
		{name: "credentials written during catalog read", replaced: true, duringCatalog: true},
		{name: "credentials written before config save", replaced: true},
		{name: "replacement config saved", replaced: true, saved: true},
		{name: "replacement refreshes before revocation replies", replaced: true, saved: true, slowRevocation: true},
		{name: "retired sign-in removed"},
	} {
		t.Run(test.name, func(t *testing.T) {
			isolateConfigEnv(t)
			const (
				person     = "p_replacement"
				retired    = "synthetic retired refresh"
				refresh    = "synthetic replacement refresh"
				access     = "at_replacement"
				passphrase = "synthetic replacement passphrase"
			)
			t.Setenv(auth.PassphraseEnvVar, passphrase)
			var issuerMu sync.Mutex
			var revoked []string
			revokeStarted := make(chan struct{})
			revokeReply := make(chan struct{})
			var allowReply sync.Once
			reply := func() { allowReply.Do(func() { close(revokeReply) }) }
			issuer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
					issuerMu.Lock()
					revoked = append(revoked, request.Token)
					issuerMu.Unlock()
					if test.slowRevocation {
						close(revokeStarted)
						<-revokeReply
					}
					respondJSON(w, http.StatusOK, `{"status":"revoked"}`)
				case "/cli/token":
					issuerMu.Lock()
					defer issuerMu.Unlock()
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
			defer reply()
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
			prepareRoidStore(t)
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
				fetchCDNConfig = func(context.Context) (*config.RemoteConfig, error) {
					return rc, writePair(refresh)
				}
			}

			started := make(chan struct{})
			release := make(chan struct{})
			var resume sync.Once
			unblock := func() { resume.Do(func() { close(release) }) }
			defer unblock()
			previous, previousWait := prepareRetiredRoidSignIn, endSignInWait
			// This test is about the order of the steps, not about the limit. The limit only ends
			// a retirement that is stuck, and then finished tells it.
			endSignInWait = time.Minute
			prepareRetiredRoidSignIn = func(ctx context.Context, cfg *config.Config) (finishRetirement, error) {
				finish, err := previous(ctx, cfg)
				if err != nil {
					return nil, err
				}
				return func(ctx context.Context, complete func(func() error) error) error {
					close(started)
					<-release
					return finish(ctx, complete)
				}, nil
			}
			t.Cleanup(func() { prepareRetiredRoidSignIn, endSignInWait = previous, previousWait })

			var retireErr error
			finished := make(chan struct{})
			go func() {
				defer close(finished)
				cmd := &cobra.Command{}
				cmd.SetErr(io.Discard)
				_, retireErr = moveOffRetiredEnvironment(cmd, old, textSignIn{out: io.Discard})
			}()
			// The retirement reads the variables that the cleanup above restores, so it ends first.
			t.Cleanup(func() {
				unblock()
				reply()
				<-finished
			})
			select {
			case <-started:
			case <-finished:
				t.Fatalf("retired cleanup did not start: %v", retireErr)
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
				key, err := store.Get(base + ".key")
				if err != nil {
					t.Fatal(err)
				}
				generation := sha256.Sum256(key)
				current.Roid.Generation = hex.EncodeToString(generation[:])
				current.DefaultClusterID = "example-cluster"
			}
			if err := current.Save(); err != nil {
				t.Fatal(err)
			}

			var replacementReader *roidauth.Session
			if test.slowRevocation {
				// Open the store before testing whether the later refresh can use the session lock.
				replacementReader, err = auth.RoidSession(current)
				if err != nil {
					t.Fatal(err)
				}
			}
			unblock()
			if test.slowRevocation {
				select {
				case <-revokeStarted:
				case <-finished:
					t.Fatalf("old-family revocation did not reach the issuer: %v", retireErr)
				}
				refreshed := make(chan error, 1)
				go func() {
					token, err := replacementReader.Bearer()
					if err == nil && token != access {
						err = errors.New("replacement did not receive its access token")
					}
					refreshed <- err
				}()
				select {
				case err := <-refreshed:
					if err != nil {
						t.Error(err)
					}
				case <-finished:
					// The issuer still holds its reply, so only the limit can end the retirement.
					t.Error("replacement refresh waited for the old-family revocation")
					reply()
					<-refreshed
				}
				reply()
			}
			<-finished
			if retireErr != nil {
				t.Fatal(retireErr)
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
			if test.slowRevocation {
				key, err := store.Get(base + ".key")
				generation := sha256.Sum256(key)
				if err != nil || hex.EncodeToString(generation[:]) != current.Roid.Generation {
					t.Fatalf("cleanup did not preserve the replacement proof key: %v", err)
				}
				token, err := store.Get(base + ".refresh")
				if err != nil || string(token) != "synthetic successor" {
					t.Fatalf("cleanup did not preserve the replacement's rotated refresh token: %v", err)
				}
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
	fetchCDNConfig = func(context.Context) (*config.RemoteConfig, error) {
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

func TestRetiredGenerationMismatchKeepsAConcurrentReplacement(t *testing.T) {
	isolateConfigEnv(t)
	t.Setenv("RUNOS_CONFIG_DIR", t.TempDir())
	stubIssuerConfig(t, retiredCDN(), nil)
	const passphrase = "synthetic retirement publication passphrase"
	t.Setenv(auth.PassphraseEnvVar, passphrase)
	const issuer = "https://identity.example.com"
	const person = "p_replacement"
	cfg := signedInOnBeta()
	cfg.AuthIssuer = issuer
	cfg.ApplyRoidLogin(issuer, person, "acct-example", "2026-01-01T00:00:00Z")
	storePath := storeRoidTestPair(t, issuer, person, "synthetic previous refresh")
	store, err := securestore.NewEncryptedFile(storePath, []byte(passphrase))
	if err != nil {
		t.Fatal(err)
	}
	issuerHash := sha256.Sum256([]byte(issuer))
	base := hex.EncodeToString(issuerHash[:6]) + "." + person
	priorKey, err := store.Get(base + ".key")
	if err != nil {
		t.Fatal(err)
	}
	priorGeneration := sha256.Sum256(priorKey)
	cfg.Roid.Generation = hex.EncodeToString(priorGeneration[:])
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	stale, err := config.LoadLocal()
	if err != nil {
		t.Fatal(err)
	}
	key, err := roidauth.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	generation := sha256.Sum256(key.Seed())
	replacement := *cfg.Roid
	replacement.Generation = hex.EncodeToString(generation[:])
	dir := filepath.Dir(storePath)
	unlock, err := filelock.Lock(filepath.Join(dir, "roid.lock"))
	if err != nil {
		t.Fatal(err)
	}
	err = cfg.PublishRoidLogin(context.Background(), replacement, stale.Roid.Generation, cfg.AccountID, func() error {
		if err := store.Set(base+".key", key.Seed()); err != nil {
			return err
		}
		return store.Set(base+".refresh", []byte("synthetic replacement refresh"))
	})
	unlock()
	if err != nil {
		t.Fatal(err)
	}
	assertUnchanged := captureRetiredLoginFiles(t, filepath.Join(dir, "config.json"), storePath)
	// This test is about the refusal, not about the limit, which also covers the open of the store.
	previousWait := endSignInWait
	endSignInWait = time.Minute
	t.Cleanup(func() { endSignInWait = previousWait })
	moved, err := moveOffRetiredEnvironment(&cobra.Command{}, stale, textSignIn{out: io.Discard})
	if moved || err == nil || !strings.Contains(err.Error(), "saved sign-in changed") ||
		!strings.Contains(err.Error(), "Run 'runos login' again to retry") || strings.Contains(err.Error(), "runos logout") {
		t.Errorf("retirement gave the wrong recovery for a newer sign-in: moved=%v, err=%v", moved, err)
	}
	assertUnchanged()
}
