package roidauth

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/config"
	"github.com/runos-official/cli/internal/securestore"
)

var errStoreFailed = errors.New("synthetic store failure")

// faultyStore breaks the use of the items with one suffix. Keychain and Secret Service write an item
// and then read it back, so a write can fail after it changed the item.
type faultyStore struct {
	securestore.Store
	suffix string
	// read fails each read of the item.
	read error
	// write fails the first write of the item, after the item changed.
	write error
	// restore fails each later write of the item, which changes nothing.
	restore error
	// during runs in the first write or read of the item.
	during func()
	done   bool
}

func (s *faultyStore) Get(item string) ([]byte, error) {
	if s.read != nil && strings.HasSuffix(item, s.suffix) {
		s.once()
		return nil, s.read
	}
	return s.Store.Get(item)
}

func (s *faultyStore) Set(item string, secret []byte) error {
	if !strings.HasSuffix(item, s.suffix) {
		return s.Store.Set(item, secret)
	}
	if s.done {
		if s.restore != nil {
			return s.restore
		}
		return s.Store.Set(item, secret)
	}
	if err := s.Store.Set(item, secret); err != nil {
		return err
	}
	s.once()
	return s.write
}

func (s *faultyStore) once() {
	if !s.done && s.during != nil {
		s.during()
	}
	s.done = true
}

// signInState is what a computer keeps of a sign-in: the record and the two credential items.
type signInState struct {
	record       config.RoidSignIn
	key, refresh []byte
}

func (r *replacement) state(t *testing.T) signInState {
	t.Helper()
	saved, err := config.LoadLocal()
	if err != nil {
		t.Fatal(err)
	}
	base := r.old.itemBaseFor(r.old.Person)
	var state signInState
	if saved.Roid != nil {
		state.record = *saved.Roid
	}
	if state.key, err = r.store.Get(base + ".key"); err != nil {
		t.Fatal(err)
	}
	if state.refresh, err = r.store.Get(base + ".refresh"); err != nil {
		t.Fatal(err)
	}
	return state
}

// requireUnchanged checks that the record and the bytes of both items are those of before.
func (r *replacement) requireUnchanged(t *testing.T, before signInState) {
	t.Helper()
	now := r.state(t)
	if now.record != before.record {
		t.Errorf("the record changed from %+v to %+v", before.record, now.record)
	}
	if !bytes.Equal(now.key, before.key) || !bytes.Equal(now.refresh, before.refresh) {
		t.Errorf("the key changed = %t, the refresh token changed = %t",
			!bytes.Equal(now.key, before.key), !bytes.Equal(now.refresh, before.refresh))
	}
}

// A stop that arrives while the new sign-in is saved, and before the record, saves nothing.
func TestAStopWhileTheSignInIsSavedKeepsTheSignInOfBefore(t *testing.T) {
	type arrange func(r *replacement) LoginPublisher
	during := func(fault faultyStore) arrange {
		return func(r *replacement) LoginPublisher {
			fault.Store, fault.during = r.store, r.cancel
			r.next.Store = &fault
			return r.publish(nil)
		}
	}
	for name, arrange := range map[string]arrange{
		"during the read of the refresh token":     during(faultyStore{suffix: ".refresh", read: errStoreFailed}),
		"during the read of the key":               during(faultyStore{suffix: ".key", read: errStoreFailed}),
		"during the write of the key":              during(faultyStore{suffix: ".key"}),
		"during the write of the refresh token":    during(faultyStore{suffix: ".refresh"}),
		"a stop that ends the write of the key":    during(faultyStore{suffix: ".key", write: errStoreFailed}),
		"a stop that ends the write of the token":  during(faultyStore{suffix: ".refresh", write: errStoreFailed}),
		"with no publisher, during the last write": func(r *replacement) LoginPublisher { during(faultyStore{suffix: ".refresh"})(r); return nil },
		"before the record is saved": func(r *replacement) LoginPublisher {
			return r.publish(func() error { r.cancel(); return nil })
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := newReplacement(t)
			before := r.state(t)
			publish := arrange(r)

			_, err := r.next.FinishLogin(r.ctx, r.tokens, r.key, nil, publish)

			if !errors.Is(err, ErrSignInInterrupted) || err.Error() != ErrSignInInterrupted.Error() {
				t.Fatalf("FinishLogin returned %v", err)
			}
			r.requireUnchanged(t, before)
			r.requireOnlyTheNewCredentialRevoked(t)
		})
	}
}

// A write that fails after it changed its item does not cost the person the sign-in of before.
func TestAWriteThatFailsAfterItChangedTheItemIsRestored(t *testing.T) {
	for _, suffix := range []string{".key", ".refresh"} {
		t.Run(suffix, func(t *testing.T) {
			r := newReplacement(t)
			before := r.state(t)
			r.next.Store = &faultyStore{Store: r.store, suffix: suffix, write: errStoreFailed}

			_, err := r.next.FinishLogin(r.ctx, r.tokens, r.key, nil, r.publish(nil))

			if !errors.Is(err, errStoreFailed) || strings.Contains(err.Error(), "restore") {
				t.Fatalf("FinishLogin returned %v", err)
			}
			r.requireUnchanged(t, before)
			r.requireOnlyTheNewCredentialRevoked(t)
		})
	}
}

// A store that takes no write left the sign-in of before as it was, and the error says no other thing.
func TestAStoreThatTakesNoWriteIsNotReportedAsALostSignIn(t *testing.T) {
	r := newReplacement(t)
	before := r.state(t)
	r.next.Store = &readOnlyStore{Store: r.store}

	_, err := r.next.FinishLogin(r.ctx, r.tokens, r.key, nil, r.publish(nil))

	if !errors.Is(err, errStoreFailed) || strings.Contains(err.Error(), "restore") {
		t.Fatalf("FinishLogin returned %v", err)
	}
	r.requireUnchanged(t, before)
}

type readOnlyStore struct{ securestore.Store }

func (*readOnlyStore) Set(string, []byte) error { return errStoreFailed }
func (*readOnlyStore) Delete(string) error      { return errStoreFailed }

// When one item cannot be restored, the other is restored and the error says what happened, also
// when a stop is the reason.
func TestAFailedRestoreIsNamedAndDoesNotStopTheOtherRestore(t *testing.T) {
	const lost = "could not restore the previous sign-in: synthetic restore failure"
	for _, test := range []struct {
		name, broken, other string
		stop                bool
	}{
		{name: "the refresh token", broken: ".refresh", other: ".key"},
		{name: "the key", broken: ".key", other: ".refresh"},
		{name: "the refresh token after a stop", broken: ".refresh", other: ".key", stop: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			r := newReplacement(t)
			before := r.state(t)
			fault := &faultyStore{Store: r.store, suffix: test.broken, restore: errors.New("synthetic restore failure")}
			r.next.Store = fault
			switch {
			case test.stop:
				fault.during = r.cancel
			case test.broken == ".refresh":
				fault.write = errStoreFailed
			default:
				// The write of the refresh token starts only after the write of the key succeeded.
				r.next.Store = &faultyStore{Store: fault, suffix: ".refresh", write: errStoreFailed}
			}

			_, err := r.next.FinishLogin(r.ctx, r.tokens, r.key, nil, r.publish(nil))

			want := errStoreFailed
			if test.stop {
				want = ErrSignInInterrupted
			}
			if !errors.Is(err, want) || !strings.Contains(err.Error(), lost) {
				t.Fatalf("FinishLogin returned %v", err)
			}
			if strings.Contains(err.Error(), "Nothing was changed") || strings.Contains(err.Error(), "\n") ||
				!strings.HasSuffix(err.Error(), "Run 'runos login' again") {
				t.Errorf("the error reads %q", err)
			}
			now := r.state(t)
			items := map[string][2][]byte{".key": {before.key, now.key}, ".refresh": {before.refresh, now.refresh}}
			if other := items[test.other]; !slices.Equal(other[0], other[1]) {
				t.Errorf("the item %s was not restored", test.other)
			}
			if revocations(r.f) != 1 {
				t.Errorf("logout calls = %d, want 1", revocations(r.f))
			}
		})
	}
}

// The stop of the identity read that the router sends to the second host is a stop, not the 404 of
// the first host.
func TestStoppingTheSecondIdentityReadIsAnInterruption(t *testing.T) {
	f := newFakeRoid(t)
	f.splitDevHosts()
	s := loginSession(t, f)
	f.approve()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f.intercept = func(_ http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/v1/me" || f.origin(r) != f.srv.URL {
			return false
		}
		cancel()
		<-r.Context().Done()
		return true
	}

	_, err := s.LoginAndPublish(ctx, nil, nil, nil)

	if !errors.Is(err, ErrSignInInterrupted) || revocations(f) != 1 {
		t.Fatalf("LoginAndPublish returned %v after %d logout calls", err, revocations(f))
	}
	if hits := f.hitsAt(f.api.URL, "/v1/me"); len(hits) != 1 || hits[0].Status != http.StatusNotFound {
		t.Errorf("API host /v1/me hits = %+v, want the 404 that came first", hits)
	}
}
