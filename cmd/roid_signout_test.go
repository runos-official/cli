package cmd

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/runos-official/cli/internal/config"
	"github.com/runos-official/cli/internal/credentialfixture"
	"github.com/runos-official/cli/internal/roidauth"
	"github.com/runos-official/cli/internal/securestore"
)

func TestLogoutKeepsTheRecordedSignInWhenRevocationAndRemovalFail(t *testing.T) {
	conductor := newFakeConductor(t)
	daemon := newFakeDaemon(t)
	writeConfig(t, conductor.server.URL, "aaaaa", false)
	var available atomic.Bool
	var calls atomic.Int32
	issuer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/cli/logout" {
			http.NotFound(w, r)
			return
		}
		calls.Add(1)
		if !available.Load() {
			http.Error(w, "service unavailable", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(issuer.Close)
	store := seedLeftoverSignIn(t, issuer.URL).(leftoverStore)
	writer, err := securestore.Open(store.opts)
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.Set("unrelated", []byte("synthetic unrelated value")); err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(store.opts.FilePath)
	if err != nil {
		t.Fatal(err)
	}
	renamed := bytes.Replace(original, []byte(`"unrelated":`), []byte(`"renamed":`), 1)
	if bytes.Equal(renamed, original) {
		t.Fatal("test store is missing the unrelated item")
	}
	if err := os.WriteFile(store.opts.FilePath, renamed, 0o600); err != nil {
		t.Fatal(err)
	}

	out, err := runLogoutCommand(t, daemon.path)
	if err == nil || strings.Contains(out, "Logged out successfully") {
		t.Errorf("logout reported success with both failures: %q, %v", out, err)
	} else {
		for _, want := range []string{"local", "server", "runos logout"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("logout error %q does not mention %q", err, want)
			}
		}
	}
	cfg, err := config.Load()
	if err != nil || cfg.Roid == nil || cfg.Roid.Issuer != issuer.URL || cfg.Roid.PersonID != leftoverPerson {
		t.Errorf("recorded sign-in was lost after failed logout: %v", err)
	}
	if calls.Load() != 1 || !store.refreshStillThere() {
		t.Error("first logout did not attempt revocation and preserve the retry credential")
	}

	available.Store(true)
	if err := os.WriteFile(store.opts.FilePath, original, 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := runLogoutCommand(t, daemon.path); err != nil || !strings.Contains(out, "Logged out successfully") {
		t.Errorf("retry did not finish logout: %q, %v", out, err)
	}
	if calls.Load() != 2 || store.refreshStillThere() || readConfig(t)["roid"] != nil {
		t.Error("retry did not revoke the recorded sign-in and remove its local credentials")
	}
}

func TestLogoutClearsTheRecordWhenOnlyRevocationFails(t *testing.T) {
	conductor := newFakeConductor(t)
	daemon := newFakeDaemon(t)
	writeConfig(t, conductor.server.URL, "aaaaa", false)
	issuer := newLeftoverIssuer(t)
	store := seedLeftoverSignIn(t, issuer.server.URL).(leftoverStore)
	issuer.server.Close()

	out, err := runLogoutCommand(t, daemon.path)
	if err != nil || !strings.Contains(out, "Logged out successfully") {
		t.Fatalf("local sign-out did not finish: %q, %v", out, err)
	}
	if store.refreshStillThere() || readConfig(t)["roid"] != nil {
		t.Fatal("local sign-in survived a server-only failure")
	}
}

func TestAPIKeyLoginPreservesTheRecordedSignInWhenTheStoreCannotOpen(t *testing.T) {
	conductor := newFakeConductor(t)
	daemon := newFakeDaemon(t)
	writeConfig(t, conductor.server.URL, "aaaaa", false)
	issuer := newLeftoverIssuer(t)
	store := seedLeftoverSignIn(t, issuer.server.URL).(leftoverStore)
	t.Setenv("RUNOS_CREDENTIAL_PASSPHRASE", "mistyped passphrase")
	cmd := newLoginTestCommand(daemon.path)
	cmd.Flags().String("account-id", "bbbbb", "")
	if err := loginWithAPIKey(cmd, "synthetic api key"); err == nil {
		t.Fatal("API key sign-in accepted a failed local cleanup")
	}
	cfg, err := config.Load()
	if err != nil || cfg.Roid == nil || cfg.Roid.Issuer != issuer.server.URL || cfg.APIKey != "" {
		t.Fatalf("API key sign-in replaced the saved credentials after local cleanup failed: %v", err)
	}
	if issuer.revokes() != 0 || !store.refreshStillThere() {
		t.Fatal("the original sign-in changed after the store could not open")
	}
}

/*
A roid sign-in that the environment no longer names (F4).

Removing the auth block from the CDN config does not end the sign-in of a person who already has
one: `runos config env <name>` clears the environment's issuer and leaves the sign-in record and its
secrets where they are, so switching back restores it. What must hold is that every path that ENDS a
sign-in (`runos logout`, another sign-in, a PAT login) revokes the recorded roid sign-in against
the issuer it was made with, whether or not the environment names that issuer today.
*/

const leftoverPerson = "p_alice"

// leftoverIssuer is a stand-in identity service that records the revokes it receives.
type leftoverIssuer struct {
	server *httptest.Server
	mu     sync.Mutex
	logout int
}

func newLeftoverIssuer(t *testing.T) *leftoverIssuer {
	t.Helper()
	li := &leftoverIssuer{}
	li.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		li.mu.Lock()
		defer li.mu.Unlock()
		if r.Method == http.MethodPost && r.URL.Path == "/cli/logout" {
			li.logout++
			w.WriteHeader(http.StatusNoContent)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(li.server.Close)
	return li
}

func (li *leftoverIssuer) revokes() int {
	li.mu.Lock()
	defer li.mu.Unlock()
	return li.logout
}

// seedLeftoverSignIn writes a config that records a roid sign-in for `issuer` while the
// environment names NO issuer, and puts that sign-in's refresh token in the encrypted credential
// file. It returns the store so the test can see whether the secret is still there.
func seedLeftoverSignIn(t *testing.T, issuer string) securestore.Store {
	t.Helper()
	t.Setenv("RUNOS_CREDENTIAL_PASSPHRASE", "test-only-passphrase")
	home := os.Getenv("HOME")
	cfgPath := filepath.Join(home, ".runos", "config.json")
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	cfg["roid"] = map[string]string{"issuer": issuer, "person_id": leftoverPerson}
	out, _ := json.Marshal(cfg)
	if err := os.WriteFile(cfgPath, out, 0o600); err != nil {
		t.Fatal(err)
	}
	opts := securestore.Options{
		Service: roidauth.StoreService, AllowEncryptedFile: true, Passphrase: []byte("test-only-passphrase"),
		FilePath: filepath.Join(home, ".runos", "roid-credentials.enc"),
	}
	credentialfixture.Prepare(t, opts.FilePath)
	store, err := securestore.Open(opts)
	if err != nil {
		t.Fatal(err)
	}
	// The item names are roidauth's: a hash of the issuer, then the person.
	sum := sha256.Sum256([]byte(issuer))
	base := hex.EncodeToString(sum[:6]) + "." + leftoverPerson
	if err := store.Set(base+".refresh", []byte("rt_test")); err != nil {
		t.Fatal(err)
	}
	if err := store.Set(base+".key", []byte("seed")); err != nil {
		t.Fatal(err)
	}
	seeded := leftoverStore{opts: opts, refresh: base + ".refresh"}
	if !seeded.refreshStillThere() {
		t.Fatal("test setup: the seeded refresh token is not readable from a fresh handle")
	}
	return seeded
}

// leftoverStore reads the credential file afresh each time, as another process would.
type leftoverStore struct {
	securestore.Store
	opts    securestore.Options
	refresh string
}

func (s leftoverStore) refreshStillThere() bool {
	store, err := securestore.Open(s.opts)
	if err != nil {
		return false
	}
	_, err = store.Get(s.refresh)
	return err == nil
}

func TestLogoutRevokesARoidSignInTheEnvironmentNoLongerNames(t *testing.T) {
	conductor := newFakeConductor(t)
	daemon := newFakeDaemon(t)
	writeConfig(t, conductor.server.URL, "aaaaa", false)
	issuer := newLeftoverIssuer(t)
	store := seedLeftoverSignIn(t, issuer.server.URL).(leftoverStore)

	if _, err := runLogoutCommand(t, daemon.path); err != nil {
		t.Fatalf("logout: %v", err)
	}
	if issuer.revokes() != 1 {
		t.Fatalf("the issuer saw %d revokes; the recorded sign-in stayed live server side", issuer.revokes())
	}
	if store.refreshStillThere() {
		t.Fatal("the refresh token stayed in the credential store after logout")
	}
}

func TestALoginWithAnAPIKeyRevokesALeftoverSignIn(t *testing.T) {
	conductor := newFakeConductor(t)
	daemon := newFakeDaemon(t)
	writeConfig(t, conductor.server.URL, "aaaaa", false)
	issuer := newLeftoverIssuer(t)
	store := seedLeftoverSignIn(t, issuer.server.URL).(leftoverStore)

	cmd := newLoginTestCommand(daemon.path)
	cmd.Flags().String("account-id", "bbbbb", "")
	if err := loginWithAPIKey(cmd, "synthetic api key"); err != nil {
		t.Fatalf("login: %v", err)
	}
	if got := readConfig(t)["roid"]; got != nil {
		t.Fatalf("the record survived a login with an API key: %v", got)
	}
	if issuer.revokes() != 1 {
		t.Fatalf("the issuer saw %d revokes; a login with an API key left the sign-in live", issuer.revokes())
	}
	if store.refreshStillThere() {
		t.Fatal("the refresh token stayed in the credential store after a login with an API key")
	}
}

func TestConfigEnvNamesALeftoverRoidSignIn(t *testing.T) {
	left := &config.Config{Roid: &config.RoidSignIn{Issuer: "https://id.example.com", PersonID: "p_alice"}}
	note := leftoverRoidNote(left)
	for _, want := range []string{"https://id.example.com", "runos logout"} {
		if !strings.Contains(note, want) {
			t.Fatalf("note %q does not say %q", note, want)
		}
	}
	live := &config.Config{AuthIssuer: "https://id.example.com/", Roid: left.Roid}
	for name, cfg := range map[string]*config.Config{
		"no record":          {},
		"sign-in still used": live,
	} {
		if got := leftoverRoidNote(cfg); got != "" {
			t.Errorf("%s: note = %q, want none", name, got)
		}
	}
}
