package roidauth

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestRefreshChecksEncryptedStoreBeforeExchange(t *testing.T) {
	issuer := newFakeRoid(t)
	path := filepath.Join(t.TempDir(), "creds.enc")
	store := openTestEncryptedStore(t, path)
	session := newTestSession(t, issuer, store)
	id := login(t, issuer, session)
	repair := damageUnrelatedEncryptedItem(t, path, session)

	reader := newTestSession(t, issuer, openTestEncryptedStore(t, path))
	reader.LockPath = session.LockPath
	reader.Person = id.PersonID
	if _, err := reader.Bearer(); err == nil {
		t.Error("refresh accepted a store with an unreadable item")
	}
	if calls := len(issuer.hitsAt(issuer.srv.URL, "/cli/token")); calls != 0 {
		t.Errorf("unwritable store allowed %d refresh exchanges, want zero", calls)
	}
	repair()
	if got, err := reader.Identity(); err != nil || got.PersonID != id.PersonID {
		t.Fatalf("refresh after repair failed: %v", err)
	}
	if calls := len(issuer.hitsAt(issuer.srv.URL, "/cli/token")); calls != 1 {
		t.Fatalf("repaired store used %d total refresh exchanges, want one", calls)
	}
}

func TestLoginChecksEncryptedStoreBeforeStartingDeviceFlow(t *testing.T) {
	issuer := newFakeRoid(t)
	path := filepath.Join(t.TempDir(), "creds.enc")
	session := newTestSession(t, issuer, openTestEncryptedStore(t, path))
	repair := damageUnrelatedEncryptedItem(t, path, session)
	issuer.approve()

	if _, err := session.Login(context.Background(), nil); err == nil {
		t.Error("login accepted a store with an unreadable item")
	}
	if calls := len(issuer.hitsAt(issuer.srv.URL, "/device/authorize")); calls != 0 {
		t.Errorf("unwritable store started %d device authorizations, want zero", calls)
	}
	repair()
	login(t, issuer, session)
}

func damageUnrelatedEncryptedItem(t *testing.T, path string, session *Session) func() {
	t.Helper()
	if err := session.Store.Set("unrelated", []byte("synthetic separate value")); err != nil {
		t.Fatal(err)
	}
	good, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	renamed := bytes.Replace(good, []byte(`"unrelated":`), []byte(`"renamed":`), 1)
	if bytes.Equal(good, renamed) {
		t.Fatal("test store is missing the unrelated item")
	}
	if err := os.WriteFile(path, renamed, 0o600); err != nil {
		t.Fatal(err)
	}
	return func() {
		t.Helper()
		if err := os.WriteFile(path, good, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}
