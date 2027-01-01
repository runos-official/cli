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
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/runos-official/cli/internal/auth"
	"github.com/runos-official/cli/internal/config"
	"github.com/runos-official/cli/internal/filelock"
	"github.com/runos-official/cli/internal/roidauth"
	"github.com/spf13/cobra"
)

func TestRetiredRevocationFailuresProtectTheReplacementSignIn(t *testing.T) {
	for _, tc := range []struct {
		name      string
		holdReply bool
	}{
		{name: "issuer waits through the deadline", holdReply: true},
		{name: "local cleanup fails after revocation"},
	} {
		t.Run(tc.name, func(t *testing.T) { testRetiredRevocationRecovery(t, tc.holdReply) })
	}
}

func testRetiredRevocationRecovery(t *testing.T, holdReply bool) {
	t.Helper()
	isolateConfigEnv(t)
	dir := t.TempDir()
	t.Setenv("RUNOS_CONFIG_DIR", dir)
	const passphrase = "synthetic retirement recovery passphrase"
	const retired = "synthetic retired refresh"
	const replacement = "synthetic replacement refresh"
	t.Setenv(auth.PassphraseEnvVar, passphrase)
	revokeStarted, revokeReply := make(chan struct{}), make(chan struct{})
	var revoked atomic.Int32
	issuer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Token        string `json:"token"`
			RefreshToken string `json:"refresh_token"`
		}
		if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&in) != nil {
			http.Error(w, "expected a token request", http.StatusBadRequest)
			return
		}
		switch r.URL.Path {
		case "/cli/logout":
			if count := revoked.Add(1); count != 1 || in.Token != retired {
				t.Error("issuer received a revocation outside the captured family")
				http.Error(w, "unexpected revocation", http.StatusBadRequest)
				return
			}
			close(revokeStarted)
			select {
			case <-revokeReply:
				respondJSON(w, http.StatusOK, `{"status":"revoked"}`)
			case <-r.Context().Done():
			}
		case "/cli/token":
			if in.RefreshToken != replacement || r.Header.Get(roidauth.ProofHeader) == "" {
				http.Error(w, "expected replacement proof and token", http.StatusBadRequest)
				return
			}
			respondJSON(w, http.StatusOK, `{"access_token":"example access","refresh_token":"example successor","expires_in":600}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(issuer.Close)
	released := false
	defer func() {
		if !released {
			close(revokeReply)
		}
	}()
	rc := retiredCDN()
	target := rc.Environments[rc.Default]
	target.Auth.Issuer = issuer.URL
	rc.Environments[rc.Default] = target
	stubIssuerConfig(t, rc, nil)

	old := signedInOnBeta()
	old.Roid.Issuer = issuer.URL
	person := old.Roid.PersonID
	storePath := storeRoidTestPair(t, issuer.URL, person, retired)
	session, err := recordedRoidSession(old)
	if err != nil {
		t.Fatal(err)
	}
	issuerHash := sha256.Sum256([]byte(issuer.URL))
	base := hex.EncodeToString(issuerHash[:6]) + "." + person
	oldKey, err := session.Store.Get(base + ".key")
	if err != nil {
		t.Fatal(err)
	}
	oldGeneration := sha256.Sum256(oldKey)
	old.Roid.Generation = hex.EncodeToString(oldGeneration[:])
	if err := old.Save(); err != nil {
		t.Fatal(err)
	}
	if !holdReply {
		prepare := prepareRetiredRoidSignIn
		prepareRetiredRoidSignIn = func(ctx context.Context, cfg *config.Config) (finishRetirement, error) {
			finish, err := prepare(ctx, cfg)
			if err != nil {
				return nil, err
			}
			return func(ctx context.Context, _ func(func() error) error) error {
				return finish(ctx, func(func() error) error { return errors.New("local config read failed") })
			}, nil
		}
		t.Cleanup(func() { prepareRetiredRoidSignIn = prepare })
	}
	done := make(chan error, 1)
	go func() {
		cmd := &cobra.Command{}
		cmd.SetErr(io.Discard)
		_, err := moveOffRetiredEnvironment(cmd, old, textSignIn{out: io.Discard})
		done <- err
	}()
	select {
	case <-revokeStarted:
	case err := <-done:
		t.Fatalf("retirement stopped before revocation: %v", err)
	case <-time.After(2 * time.Second):
		t.Fatal("retirement did not reach the issuer")
	}

	current, err := config.LoadLocal()
	if err != nil || current.Env != rc.Default {
		t.Fatalf("retirement did not publish the new environment: %v", err)
	}
	key, err := roidauth.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	generation := sha256.Sum256(key.Seed())
	record := config.RoidSignIn{Issuer: issuer.URL, PersonID: person, Generation: hex.EncodeToString(generation[:])}
	unlock, err := filelock.Lock(session.LockPath)
	if err != nil {
		t.Fatal(err)
	}
	err = current.PublishRoidLogin(context.Background(), record, "", "acct-example", func() error {
		if err := session.Store.Set(base+".key", key.Seed()); err != nil {
			return err
		}
		return session.Store.Set(base+".refresh", []byte(replacement))
	})
	unlock()
	if err != nil {
		t.Fatal(err)
	}
	if token, err := session.Bearer(); err != nil || token != "example access" {
		t.Fatalf("replacement could not refresh while revocation waited: %v", err)
	}
	unchanged := captureRetiredLoginFiles(t, filepath.Join(dir, "config.json"), storePath)
	if !holdReply {
		close(revokeReply)
		released = true
	}
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "Run 'runos login' again to retry") || strings.Contains(err.Error(), "runos logout") {
			t.Errorf("recovery could discard the replacement sign-in: %v", err)
		} else if !holdReply && !strings.Contains(err.Error(), "saved sign-in changed") {
			t.Errorf("recovery did not recognize the published replacement: %v", err)
		}
	case <-time.After(endSignInWait + time.Second):
		t.Fatal("retired cleanup did not return by its deadline")
	}
	unchanged()
	stored, err := session.Store.Get(base + ".refresh")
	if err != nil || string(stored) != "example successor" {
		t.Fatalf("replacement lost its rotated refresh token: %v", err)
	}
	if revoked.Load() != 1 {
		t.Error("expected one revocation of the captured family")
	}
}
