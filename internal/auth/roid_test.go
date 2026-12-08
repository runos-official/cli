package auth

import (
	"errors"
	"testing"

	"github.com/runos-official/cli/internal/config"
	"github.com/runos-official/cli/internal/securestore"
)

func roidConfig() *config.Config {
	c := &config.Config{AuthIssuer: "https://id.example.com", ConductorURL: "https://api.example.com"}
	c.ApplyRoidLogin("https://id.example.com", "p_alice", "acct1", "2026-10-15T00:00:00Z")
	return c
}

func TestKindRanksTheRoidSignInBelowSecretsAndAboveFirebase(t *testing.T) {
	t.Setenv(APIKeyEnvVar, "")
	c := roidConfig()
	if got := Kind(c); got != CredentialRoid || got.IsSecretCredential() {
		t.Fatalf("roid sign-in kind = %q (secret %v), want %q and not a secret", got, got.IsSecretCredential(), CredentialRoid)
	}
	c.Firebase = &config.FirebaseConfig{APIKey: "fb"}
	if got := Kind(c); got != CredentialRoid {
		t.Fatalf("with a Firebase config too, kind = %q", got)
	}
	c.APIKey = "secret"
	if got := Kind(c); got != CredentialStoredKey {
		t.Fatalf("a stored secret must win, kind = %q", got)
	}
	t.Setenv(APIKeyEnvVar, "secret-env")
	if got := Kind(c); got != CredentialEnvKey {
		t.Fatalf("the env secret must win, kind = %q", got)
	}
}

func TestARoidSignInForAnotherIssuerIsNotUsed(t *testing.T) {
	t.Setenv(APIKeyEnvVar, "")
	c := roidConfig()
	c.AuthIssuer = "https://id.other.example.com"
	if got := Kind(c); got == CredentialRoid {
		t.Fatal("a sign-in to another issuer was picked")
	}
	if HasCredentials(c) {
		t.Fatal("a sign-in to another issuer counted as present")
	}
}

type emptyStore struct{}

func (emptyStore) Get(string) ([]byte, error) { return nil, securestore.ErrNotFound }
func (emptyStore) Set(string, []byte) error   { return nil }
func (emptyStore) Delete(string) error        { return securestore.ErrNotFound }
func (emptyStore) Kind() string               { return "empty" }

func TestResolveTokenWithAMissingStoredSecretSaysNotAuthenticated(t *testing.T) {
	t.Setenv(APIKeyEnvVar, "")
	// RoidSession creates the config dir for its lock file; keep it off the real ~/.runos.
	t.Setenv("HOME", t.TempDir())
	restore := openRoidStore
	openRoidStore = func() (securestore.Store, error) { return emptyStore{}, nil }
	t.Cleanup(func() { openRoidStore = restore; resetRoidSessions() })
	_, err := ResolveToken(roidConfig())
	if !errors.Is(err, ErrNotAuthenticated) {
		t.Fatalf("err = %v, want ErrNotAuthenticated", err)
	}
}

func TestResolveTokenReportsANoSecureStoreHostPlainly(t *testing.T) {
	t.Setenv(APIKeyEnvVar, "")
	t.Setenv("HOME", t.TempDir())
	restore := openRoidStore
	openRoidStore = func() (securestore.Store, error) {
		return nil, &securestore.NoSecureStoreError{Reason: "no OS credential store on this host"}
	}
	t.Cleanup(func() { openRoidStore = restore; resetRoidSessions() })
	_, err := ResolveToken(roidConfig())
	var nss *securestore.NoSecureStoreError
	if !errors.As(err, &nss) {
		t.Fatalf("err = %v, want the no-secure-store error, not a sign-out", err)
	}
}

// After a fresh sign-in inside one process (`runos vpn up` asks for one), the session that signed
// the person out first must not be reused: Logout empties its person, and the new sign-in is made
// on another session object, so the cached one would answer "not signed in" right after approval.
func TestASessionEmptiedByLogoutIsNotReusedForTheSamePerson(t *testing.T) {
	t.Setenv(APIKeyEnvVar, "")
	// RoidSession creates the config dir for its lock file; keep it off the real ~/.runos.
	t.Setenv("HOME", t.TempDir())
	restore := openRoidStore
	openRoidStore = func() (securestore.Store, error) { return emptyStore{}, nil }
	t.Cleanup(func() { openRoidStore = restore; resetRoidSessions() })
	resetRoidSessions()
	cfg := roidConfig()
	first, err := RoidSession(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if first.Person != "p_alice" {
		t.Fatalf("session person = %q", first.Person)
	}
	first.Person = "" // what Session.Logout leaves behind
	second, err := RoidSession(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if second.Person != "p_alice" {
		t.Fatalf("the cached session that Logout emptied was reused: person %q", second.Person)
	}
}
