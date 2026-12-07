package roidauth

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/runos-official/cli/internal/securestore"
)

func TestAccessRecordIsBoundToTheCurrentSignIn(t *testing.T) {
	issuer := newFakeRoid(t)
	store := newMemStore()
	session := newTestSession(t, issuer, store)
	login(t, issuer, session)
	refresh := string(session.CaptureRefresh())
	key := session.key
	original, err := store.Get(session.accessItem())
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name   string
		change func(*Session) (string, *Key, []byte)
		valid  bool
	}{
		{"matching", func(*Session) (string, *Key, []byte) { return refresh, key, original }, true},
		{"another issuer", func(s *Session) (string, *Key, []byte) {
			s.Issuer = "https://issuer.example.com"
			return refresh, key, original
		}, false},
		{"another profile", func(s *Session) (string, *Key, []byte) {
			s.LockPath = filepath.Join(t.TempDir(), "roid.lock")
			return refresh, key, original
		}, false},
		{"invalid API binding", func(*Session) (string, *Key, []byte) {
			var record accessRecord
			if err := json.Unmarshal(original, &record); err != nil {
				t.Fatal(err)
			}
			record.APIContext = subjectHash("https://api.example.com")
			raw, err := json.Marshal(record)
			if err != nil {
				t.Fatal(err)
			}
			return refresh, key, raw
		}, false},
		{"another person", func(s *Session) (string, *Key, []byte) {
			s.Person = "p_other"
			return refresh, key, original
		}, false},
		{"replacement key", func(*Session) (string, *Key, []byte) {
			replacement, err := NewKey()
			if err != nil {
				t.Fatal(err)
			}
			return refresh, replacement, original
		}, false},
		{"refresh advanced", func(*Session) (string, *Key, []byte) {
			return "synthetic successor", key, original
		}, false},
		{"malformed", func(*Session) (string, *Key, []byte) {
			return refresh, key, []byte(`{"token":`)
		}, false},
		{"renewal boundary", func(s *Session) (string, *Key, []byte) {
			var record accessRecord
			if err := json.Unmarshal(original, &record); err != nil {
				t.Fatal(err)
			}
			s.Client.Now = func() time.Time { return record.ExpiresAt.Add(-accessSkew) }
			return refresh, key, original
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reader := newTestSession(t, issuer, newMemStore())
			reader.Person, reader.LockPath = session.Person, session.LockPath
			refresh, key, raw := tc.change(reader)
			if err := reader.Store.Set(reader.accessItem(), raw); err != nil {
				t.Fatal(err)
			}
			record, err := reader.readAccess(refresh, key, reader.now())
			if err != nil || (record.Token != "") != tc.valid {
				t.Fatalf("cache hit = %t, want %t (error %v)", record.Token != "", tc.valid, err)
			}
		})
	}
}

func TestRebindAccessKeepsExpiryAndConfiguredProofTargets(t *testing.T) {
	issuer := newFakeRoid(t)
	store := newMemStore()
	first := newTestSession(t, issuer, store)
	first.ProofHosts = []string{"direct.example.com"}
	login(t, issuer, first)
	refresh := string(first.CaptureRefresh())
	original, err := first.readAccess(refresh, first.key, first.now())
	if err != nil || original.Token == "" {
		t.Fatalf("could not read issued access: %v", err)
	}

	second := newTestSession(t, issuer, store)
	second.Person, second.LockPath = first.Person, first.LockPath
	second.Client = NewClientWithAPI(issuer.srv.URL, "https://fronted.example.com")
	second.ProofHosts = []string{"fronted.example.com"}
	originalRaw, err := store.Get(first.accessItem())
	if err != nil {
		t.Fatal(err)
	}
	token, err := second.Bearer()
	if err != nil || token != original.Token {
		t.Fatalf("changed API mapping did not reuse family access: %v", err)
	}
	raw, err := store.Get(second.accessItem())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(raw, originalRaw) {
		t.Fatal("an API mapping change rewrote the protected access record")
	}
	record, err := second.readAccess(refresh, first.key, second.now())
	if err != nil || record.Token != token {
		t.Fatalf("access record could not be bound to the second mapping: %v", err)
	}
	if record.APIContext != original.APIContext || record.Binding != original.Binding ||
		!record.ExpiresAt.Equal(original.ExpiresAt) || !record.PublishedAt.Equal(original.PublishedAt) {
		t.Fatal("API mapping did not preserve the recorded publication and expiry")
	}
	for _, host := range []string{"direct.example.com", "fronted.example.com"} {
		if _, ok := defaultRegistry.lookup(token, host); !ok {
			t.Errorf("missing proof registration for %s", host)
		}
	}
	if _, ok := defaultRegistry.lookup(token, "unconfigured.example.com"); ok {
		t.Error("proof transport authorized an unconfigured target")
	}
}

func TestAccessMarginUsesConfirmedPublicationAndAbsoluteExpiry(t *testing.T) {
	issuer := newFakeRoid(t)
	issuer.accessTTL = 25
	s := newTestSession(t, issuer, newMemStore())
	issuedAt := time.Now()
	s.Client.Now = func() time.Time { return issuedAt }
	login(t, issuer, s)
	refresh, key := string(s.CaptureRefresh()), s.key
	expiresAt := issuedAt.Add(25 * time.Second)
	for _, tc := range []struct {
		name       string
		start, now time.Time
		wantToken  bool
	}{
		{"published during wait", issuedAt.Add(-time.Second), expiresAt.Add(-time.Second), true},
		{"published before request", issuedAt.Add(time.Second), expiresAt.Add(-time.Second), false},
		{"expired during wait", issuedAt.Add(-time.Second), expiresAt, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s.Client.Now = func() time.Time { return tc.now }
			record, err := s.readAccess(refresh, key, tc.start)
			if err != nil || (record.Token != "") != tc.wantToken {
				t.Fatalf("cache hit = %t, want %t (error %v)", record.Token != "", tc.wantToken, err)
			}
		})
	}
}

type accessFaultStore struct {
	securestore.Store
	readItem, writeItem string
	err                 error
}

func (s accessFaultStore) Get(item string) ([]byte, error) {
	if item == s.readItem {
		return nil, s.err
	}
	return s.Store.Get(item)
}

func (s accessFaultStore) Set(item string, secret []byte) error {
	if item == s.writeItem {
		return s.err
	}
	return s.Store.Set(item, secret)
}

func TestAccessStoreReadFailureDoesNotSpendRefresh(t *testing.T) {
	issuer := newFakeRoid(t)
	store := newMemStore()
	session := newTestSession(t, issuer, store)
	login(t, issuer, session)
	storeErr := errors.New("synthetic store read failure")
	session.Store = accessFaultStore{Store: store, readItem: session.accessItem(), err: storeErr}
	if token, err := session.Bearer(); token != "" || !errors.Is(err, storeErr) {
		t.Fatalf("Bearer returned a token or lost the store error: %v", err)
	}
	if calls := len(issuer.hitsAt(issuer.srv.URL, "/cli/token")); calls != 0 {
		t.Fatalf("store read failure sent %d exchanges, want zero", calls)
	}
}

func TestInvalidCacheEncodingIsAMiss(t *testing.T) {
	issuer := newFakeRoid(t)
	store := newMemStore()
	session := newTestSession(t, issuer, store)
	login(t, issuer, session)
	session.Store = accessFaultStore{Store: store, readItem: session.accessItem(), err: base64.CorruptInputError(0)}
	if token, err := session.Bearer(); token == "" || err != nil {
		t.Fatalf("encoding failure did not renew access: %v", err)
	}
	if calls := len(issuer.hitsAt(issuer.srv.URL, "/cli/token")); calls != 1 {
		t.Fatalf("encoding failure sent %d exchanges, want one", calls)
	}
}

func TestAccessWriteFailurePreservesCommittedRefresh(t *testing.T) {
	issuer := newFakeRoid(t)
	store := newMemStore()
	session := newTestSession(t, issuer, store)
	login(t, issuer, session)
	original := string(session.CaptureRefresh())
	originalAccess := session.access
	if err := store.Set(session.accessItem(), []byte("damaged cache record")); err != nil {
		t.Fatal(err)
	}
	session.Store = accessFaultStore{Store: store, writeItem: session.accessItem(), err: errors.New("synthetic cache write failure")}
	access, err := session.Bearer()
	if err != nil || access == "" || access == originalAccess || string(session.CaptureRefresh()) == original {
		t.Fatalf("renewal did not return the new access and commit its successor: %v", err)
	}

	reader := newTestSession(t, issuer, store)
	reader.Person, reader.LockPath = session.Person, session.LockPath
	if _, err := reader.Bearer(); err != nil {
		t.Fatalf("a fresh process could not renew the committed successor: %v", err)
	}
	if calls := len(issuer.hitsAt(issuer.srv.URL, "/cli/token")); calls != 2 {
		t.Fatalf("issuer saw %d exchanges, want two successful renewals", calls)
	}
}

type publicationFaultStore struct {
	securestore.Store
	accessItem string
	failed     bool
}

func (s *publicationFaultStore) Set(item string, secret []byte) error {
	if item == s.accessItem {
		var record accessRecord
		if json.Unmarshal(secret, &record) == nil && !record.PublishedAt.IsZero() {
			s.failed = true
			return errors.New("synthetic publication stamp write failure")
		}
	}
	return s.Store.Set(item, secret)
}

func TestPublicationStampWriteFailureKeepsCommittedAccess(t *testing.T) {
	issuer := newFakeRoid(t)
	store := newMemStore()
	session := newTestSession(t, issuer, store)
	login(t, issuer, session)
	if err := store.Delete(session.accessItem()); err != nil {
		t.Fatal(err)
	}
	fault := &publicationFaultStore{Store: store, accessItem: session.accessItem()}
	session.Store = fault
	access, err := session.Bearer()
	if err != nil || access == "" || !fault.failed {
		t.Fatalf("could not obtain access when the publication stamp failed: %v", err)
	}
	reader := newTestSession(t, issuer, store)
	reader.Person, reader.LockPath = session.Person, session.LockPath
	if reused, err := reader.Bearer(); reused != access || err != nil {
		t.Fatalf("reader did not find the committed access: %v", err)
	}
	if calls := len(issuer.hitsAt(issuer.srv.URL, "/cli/token")); calls != 1 {
		t.Fatalf("issuer saw %d exchanges, want one renewal", calls)
	}
}

func TestRefreshWriteFailureDoesNotPublishAccess(t *testing.T) {
	issuer := newFakeRoid(t)
	store := newMemStore()
	session := newTestSession(t, issuer, store)
	login(t, issuer, session)
	if err := store.Delete(session.accessItem()); err != nil {
		t.Fatal(err)
	}
	writeErr := errors.New("synthetic refresh write failure")
	session.Store = accessFaultStore{Store: store, writeItem: session.refreshItem(), err: writeErr}
	if token, err := session.Bearer(); token != "" || !errors.Is(err, writeErr) {
		t.Fatalf("Bearer returned a token or lost the store error: %v", err)
	}
	if _, err := store.Get(session.accessItem()); !errors.Is(err, securestore.ErrNotFound) {
		t.Fatalf("access record after failed successor write: %v", err)
	}
}

func TestOpenSessionRevalidatesAfterReplacementAndSignOut(t *testing.T) {
	issuer := newFakeRoid(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "creds.enc")
	session := newTestSession(t, issuer, openTestEncryptedStore(t, path))
	session.LockPath = filepath.Join(dir, "roid.lock")
	session.ProofHosts = []string{"api.example.com"}
	login(t, issuer, session)
	oldAccess, err := session.Bearer()
	if err != nil {
		t.Fatal(err)
	}

	replacement := newTestSession(t, issuer, openTestEncryptedStore(t, path))
	replacement.LockPath = session.LockPath
	replacement.ProofHosts = session.ProofHosts
	login(t, issuer, replacement)
	reused, err := session.Bearer()
	if err != nil || reused == oldAccess || reused != replacement.access {
		t.Fatalf("open session did not use the replacement credential: %v", err)
	}
	if _, ok := defaultRegistry.lookup(oldAccess, "api.example.com"); ok {
		t.Error("the process still proves the replaced access token")
	}

	if err := replacement.Logout(); err != nil {
		t.Fatal(err)
	}
	if token, err := session.Bearer(); token != "" || !errors.Is(err, ErrNotSignedIn) {
		t.Fatalf("open session after local sign-out: %v", err)
	}
	if calls := len(issuer.hitsAt(issuer.srv.URL, "/cli/token")); calls != 0 {
		t.Fatalf("replacement and sign-out sent %d refresh exchanges, want zero", calls)
	}
}
