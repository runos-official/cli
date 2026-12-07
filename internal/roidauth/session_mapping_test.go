package roidauth

import (
	"errors"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/runos-official/cli/internal/api"
	"github.com/runos-official/cli/internal/securestore"
)

func TestStoreFailureKeepsOtherMappingsProof(t *testing.T) {
	issuer := newFakeRoid(t)
	issuer.allowBothIdentityOrigins = true
	issuer.splitAPIHost()
	InstallProofTransport()

	store := newMemStore()
	first := newTestSession(t, issuer, store)
	first.ProofHosts = []string{issuer.srv.Listener.Addr().String()}
	login(t, issuer, first)
	firstToken, err := first.Bearer()
	if err != nil {
		t.Fatal(err)
	}

	second := newTestSession(t, issuer, store)
	second.Person, second.LockPath = first.Person, first.LockPath
	second.Client = NewClientWithAPI(issuer.srv.URL, issuer.api.URL)
	origin, err := url.Parse(issuer.api.URL)
	if err != nil {
		t.Fatal(err)
	}
	second.ProofHosts = []string{origin.Host}
	secondToken, err := second.Bearer()
	if err != nil || secondToken != firstToken {
		t.Fatalf("second mapping did not resolve the shared token: %v", err)
	}
	client := api.NewClient(issuer.api.URL)
	check := func(want int) {
		t.Helper()
		result, err := client.Do(http.MethodGet, "/v1/me", secondToken, nil)
		if err != nil {
			t.Fatal(err)
		}
		if result.StatusCode != want {
			t.Errorf("protected read returned %d, want %d", result.StatusCode, want)
		}
	}
	check(http.StatusOK)

	readErr := errors.New("synthetic backend read failure")
	first.Store = accessFaultStore{Store: store, readItem: first.accessItem(), err: readErr}
	if _, err := first.Bearer(); !errors.Is(err, readErr) {
		t.Fatalf("first mapping lost its store error: %v", err)
	}
	if _, ok := defaultRegistry.lookup(firstToken, first.ProofHosts[0]); ok {
		t.Error("failed mapping retained its proof registration")
	}
	check(http.StatusOK)

	first.Store = store
	if err := first.Logout(); err != nil {
		t.Fatal(err)
	}
	if _, ok := defaultRegistry.lookup(secondToken, origin.Host); ok {
		t.Error("proof registration survived definitive sign-out")
	}
	check(http.StatusUnauthorized)
}

func TestReplacementInvalidatesProofForAllMappings(t *testing.T) {
	issuer := newFakeRoid(t)
	store := newMemStore()
	first := newTestSession(t, issuer, store)
	first.ProofHosts = []string{"first.example.com"}
	login(t, issuer, first)
	second := newTestSession(t, issuer, store)
	second.LockPath, second.Person = first.LockPath, first.Person
	second.Client = NewClientWithAPI(issuer.srv.URL, "https://second.example.com")
	second.ProofHosts = []string{"second.example.com"}
	old, err := second.Bearer()
	if err != nil || old != first.access {
		t.Fatalf("second mapping did not resolve the shared token: %v", err)
	}

	replacement := newTestSession(t, issuer, store)
	replacement.LockPath = first.LockPath
	login(t, issuer, replacement)
	for _, host := range []string{"first.example.com", "second.example.com"} {
		if _, ok := defaultRegistry.lookup(old, host); ok {
			t.Errorf("proof registration for %s survived a same-slot replacement", host)
		}
	}
}

type delayedMappingStore struct {
	securestore.Store
	accessItem string
	delay      func()
}

func (s delayedMappingStore) Set(item string, raw []byte) error {
	if item == s.accessItem {
		s.delay()
	}
	return s.Store.Set(item, raw)
}

func TestMappingChangeDoesNotReturnExpiredAccess(t *testing.T) {
	issuer := newFakeRoid(t)
	issuer.accessTTL = 25
	store := newMemStore()
	first := newTestSession(t, issuer, store)
	now := time.Now()
	first.Client.Now = func() time.Time { return now }
	login(t, issuer, first)
	original := first.access
	expiry := now.Add(25 * time.Second)
	now = expiry.Add(-time.Second)

	second := newTestSession(t, issuer, store)
	second.Person, second.LockPath = first.Person, first.LockPath
	second.Client = NewClientWithAPI(issuer.srv.URL, "https://alternate.example.com")
	second.Client.Now = func() time.Time { return now }
	second.Store = delayedMappingStore{Store: store, accessItem: first.accessItem(), delay: func() {
		now = expiry.Add(time.Second)
	}}
	access, err := second.Bearer()
	if err == nil && access == original && !now.Before(expiry) {
		t.Error("mapping change returned the original token after expiry")
	}
}
