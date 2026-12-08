package roidauth

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestEncryptedReplacementWorksThroughAnAlreadyOpenStore(t *testing.T) {
	issuer := newFakeRoid(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "creds.enc")
	lock := filepath.Join(dir, "roid.lock")

	current := newTestSession(t, issuer, openTestEncryptedStore(t, path))
	current.LockPath = lock
	id := login(t, issuer, current)
	retirement, err := current.CaptureRetirement(context.Background(), "", nil)
	if err != nil || len(retirement.refresh) == 0 {
		t.Fatalf("capture the original sign-in: %v", err)
	}
	issuer.mu.Lock()
	oldFamily := issuer.refresh[string(retirement.refresh)]
	issuer.mu.Unlock()
	reader := newTestSession(t, issuer, openTestEncryptedStore(t, path))
	reader.LockPath = lock
	reader.Person = id.PersonID

	replacement := newTestSession(t, issuer, openTestEncryptedStore(t, path))
	replacement.LockPath = lock
	login(t, issuer, replacement)
	if err := retirement.Finish(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if current.SignedInPerson() != "" {
		t.Error("retirement retained the old access token in memory")
	}
	if got, err := reader.Identity(); err != nil || got.PersonID != id.PersonID {
		t.Fatalf("the open store did not use the replacement sign-in: %v", err)
	}
	issuer.mu.Lock()
	revoked, oldRevoked := len(issuer.revoked), issuer.revoked[oldFamily]
	issuer.mu.Unlock()
	if revoked != 1 || !oldRevoked {
		t.Fatalf("replacement revoked %d families, want exactly the old family", revoked)
	}
}

// A new sign-in must not end the current one until the person has approved the new one. A
// sign-in that is cancelled, expires or is killed before approval has to leave the person signed in.

func TestAnUnapprovedReplacementLeavesTheCurrentSignInWorking(t *testing.T) {
	f := newFakeRoid(t)
	store := newMemStore()
	current := newTestSession(t, f, store)
	login(t, f, current)
	before := len(store.items)

	// A second sign-in that nobody approves: the context ends while it polls.
	replacement := newTestSession(t, f, store)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	f.mu.Lock()
	f.approved = false
	f.mu.Unlock()
	if _, err := replacement.Login(ctx, nil); err == nil {
		t.Fatal("a sign-in nobody approved succeeded")
	}

	if f.logouts != 0 {
		t.Fatalf("the server was asked to revoke the current sign-in %d time(s) by a sign-in that never finished", f.logouts)
	}
	if len(store.items) != before {
		t.Fatalf("store items %d, want %d: an unfinished sign-in changed the stored secrets", len(store.items), before)
	}
	if _, err := current.Bearer(); err != nil {
		t.Fatalf("the current sign-in stopped working: %v", err)
	}
}

func TestTheOldTokenIsRevokedAfterTheSameCredentialStoreSlotsAreOverwritten(t *testing.T) {
	f := newFakeRoid(t)
	store := newMemStore()
	current := newTestSession(t, f, store)
	login(t, f, current)

	// The token the new sign-in will replace, read before the new sign-in overwrites it. The
	// same person signs in again, so the new secrets land in the same store slots.
	retirement, err := current.CaptureRetirement(context.Background(), "", nil)
	if err != nil || len(retirement.refresh) == 0 {
		t.Fatalf("capture the original sign-in: %v", err)
	}
	replacement := newTestSession(t, f, store)
	replacement.LockPath = current.LockPath
	const replacementHost = "replacement.example.com"
	replacement.ProofHosts = []string{replacementHost}
	login(t, f, replacement)

	if err := retirement.Finish(context.Background(), nil); err != nil {
		t.Fatalf("revoke the old sign-in: %v", err)
	}
	if _, ok := defaultRegistry.lookup(replacement.access, replacementHost); !ok {
		t.Fatal("retiring the old generation disabled the replacement's proof")
	}

	if f.logouts != 1 {
		t.Fatalf("logouts %d, want exactly 1 for the replaced sign-in", f.logouts)
	}
	// The new sign-in is untouched: the store still holds its secrets, and a fresh session built
	// from the store can use them.
	if len(store.items) != 3 {
		t.Fatalf("store items %d, want the new sign-in's refresh token, key and access record", len(store.items))
	}
	fresh := newTestSession(t, f, store)
	fresh.LockPath = replacement.LockPath
	fresh.Person = replacement.SignedInPerson()
	if access, err := fresh.Bearer(); err != nil || access != replacement.access {
		t.Fatalf("the replacement could not reuse its cached access after retirement: %v", err)
	}
	if got := len(f.hitsAt(f.srv.URL, "/cli/token")); got != 0 {
		t.Errorf("retirement caused %d replacement refreshes, want zero", got)
	}
	// And the old family really is gone on the server.
	f.mu.Lock()
	revokedFamilies := 0
	for _, r := range f.revoked {
		if r {
			revokedFamilies++
		}
	}
	f.mu.Unlock()
	if revokedFamilies != 1 {
		t.Fatalf("revoked families %d, want 1", revokedFamilies)
	}
}

func TestRetirementInvalidatesProofWhenCapturedCredentialsAreRemoved(t *testing.T) {
	issuer := newFakeRoid(t)
	store := newMemStore()
	first := newTestSession(t, issuer, store)
	first.ProofHosts = []string{"first.example.com"}
	login(t, issuer, first)
	second := newTestSession(t, issuer, store)
	second.LockPath, second.Person = first.LockPath, first.Person
	second.ProofHosts = []string{"second.example.com"}
	access, err := second.Bearer()
	if err != nil || access != first.access {
		t.Fatalf("the second mapping did not reuse the first mapping's access: %v", err)
	}
	retirement, err := first.CaptureRetirement(context.Background(), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	configBusy := errors.New("the config is busy")
	err = retirement.Finish(context.Background(), func(remove func() error) error {
		if remove == nil {
			t.Fatal("retirement did not match the captured generation")
		}
		return configBusy
	})
	if !errors.Is(err, configBusy) || len(store.items) != 3 {
		t.Fatalf("the failed config step changed stored credentials: %v", err)
	}
	for _, host := range []string{"first.example.com", "second.example.com"} {
		if _, ok := defaultRegistry.lookup(access, host); !ok {
			t.Errorf("the failed config step removed the proof registration for %s", host)
		}
	}
	if err := retirement.Finish(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if len(store.items) != 0 || first.SignedInPerson() != "" {
		t.Error("completed retirement retained the current credentials")
	}
	for _, host := range []string{"first.example.com", "second.example.com"} {
		if _, ok := defaultRegistry.lookup(access, host); ok {
			t.Errorf("completed retirement retained the proof registration for %s", host)
		}
	}
}
