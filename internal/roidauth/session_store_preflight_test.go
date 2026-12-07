package roidauth

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestEncryptedSessionRequiresWritableStagingBeforeIssuerCalls(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("requires an unprivileged user and Unix directory permissions")
	}
	for _, operation := range []struct {
		name, endpoint string
	}{
		{name: "refresh", endpoint: "/cli/token"},
		{name: "login", endpoint: "/device/authorize"},
	} {
		t.Run(operation.name, func(t *testing.T) {
			issuer := newFakeRoid(t)
			dir := t.TempDir()
			path := filepath.Join(dir, "creds.enc")
			store := openTestEncryptedStore(t, path)
			session := newTestSession(t, issuer, store)

			var attempt func() error
			if operation.name == "refresh" {
				id := login(t, issuer, session)
				if err := store.Delete(session.accessItem()); err != nil {
					t.Fatal(err)
				}
				reader := newTestSession(t, issuer, openTestEncryptedStore(t, path))
				reader.LockPath = session.LockPath
				reader.Person = id.PersonID
				attempt = func() error {
					_, err := reader.Bearer()
					return err
				}
			} else {
				issuer.approve()
				attempt = func() error {
					_, err := session.Login(context.Background(), nil)
					return err
				}
			}
			if err := os.Chmod(dir, 0o500); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
			if _, err := os.ReadFile(path); err != nil {
				t.Fatalf("fixture credential file must remain readable: %v", err)
			}
			if err := attempt(); !errors.Is(err, os.ErrPermission) {
				t.Errorf("read-only credential directory returned %v, want permission error", err)
			}
			if calls := len(issuer.hitsAt(issuer.srv.URL, operation.endpoint)); calls != 0 {
				t.Errorf("read-only credential directory allowed %d issuer calls, want zero", calls)
			}

			if err := os.Chmod(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := attempt(); err != nil {
				t.Fatalf("retry after restoring write permission: %v", err)
			}
			if calls := len(issuer.hitsAt(issuer.srv.URL, operation.endpoint)); calls != 1 {
				t.Fatalf("successful retry yielded %d total issuer calls, want one", calls)
			}
			entries, err := os.ReadDir(dir)
			if err != nil {
				t.Fatal(err)
			}
			if len(entries) != 2 {
				t.Fatalf("credential file and lock should be the only files after retry: %v", entries)
			}
		})
	}
}

func TestRefreshChecksEncryptedStoreBeforeExchange(t *testing.T) {
	issuer := newFakeRoid(t)
	path := filepath.Join(t.TempDir(), "creds.enc")
	store := openTestEncryptedStore(t, path)
	session := newTestSession(t, issuer, store)
	id := login(t, issuer, session)
	if err := store.Delete(session.accessItem()); err != nil {
		t.Fatal(err)
	}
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
