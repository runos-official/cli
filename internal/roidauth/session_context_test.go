package roidauth

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/runos-official/cli/internal/filelock"
	"github.com/runos-official/cli/internal/securestore"
)

// dueForRenewal is a signed-in session whose next token needs a renewal.
func dueForRenewal(t *testing.T) (*fakeRoid, *memStore, *Session) {
	t.Helper()
	f := newFakeRoid(t)
	store := newMemStore()
	first := newTestSession(t, f, store)
	login(t, f, first)
	if err := store.Delete(first.accessItem()); err != nil {
		t.Fatal(err)
	}
	next := newTestSession(t, f, store)
	next.LockPath, next.Person = first.LockPath, first.Person
	return f, store, next
}

func renewals(f *fakeRoid) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.refreshes
}

func TestAWaitForTheSessionLockEndsWithItsContext(t *testing.T) {
	f, _, s := dueForRenewal(t)
	unlock, err := filelock.Lock(s.LockPath)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	ended := make(chan error, 1)
	go func() {
		_, err := s.BearerContext(ctx)
		ended <- err
	}()

	select {
	case err := <-ended:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("error %v, want the end of the context", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the wait for the lock did not end with its context")
	}
	if got := renewals(f); got != 0 {
		t.Errorf("%d renewals were sent", got)
	}
}

// stoppingStore ends a context while the session reads its key, which is after it has the lock.
type stoppingStore struct {
	securestore.Store
	stop context.CancelFunc
}

func (s stoppingStore) Get(item string) ([]byte, error) {
	if strings.HasSuffix(item, ".key") {
		s.stop()
	}
	return s.Store.Get(item)
}

func TestARenewalIsNotSentAfterItsContextEnded(t *testing.T) {
	f, store, s := dueForRenewal(t)
	held := string(store.items[s.refreshItem()])
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.Store = stoppingStore{Store: store, stop: cancel}

	if _, err := s.BearerContext(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("error %v, want the cancelled context", err)
	}
	if got := renewals(f); got != 0 || string(store.items[s.refreshItem()]) != held {
		t.Errorf("%d renewals were sent, or the stored token changed", got)
	}
}

type cancelOnWriteCheck struct {
	securestore.Store
	cancel context.CancelFunc
}

func (s cancelOnWriteCheck) CheckWrite(map[string]int) error {
	s.cancel()
	return nil
}

func TestCancellationDuringWriteCheckPreventsRenewal(t *testing.T) {
	f, store, s := dueForRenewal(t)
	held := string(store.items[s.refreshItem()])
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.Store = cancelOnWriteCheck{Store: store, cancel: cancel}

	if _, err := s.BearerContext(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("error %v, want the cancelled context", err)
	}
	if got := renewals(f); got != 0 {
		t.Errorf("sent %d renewals after cancellation", got)
	}
	if string(store.items[s.refreshItem()]) != held {
		t.Error("the stored refresh token changed")
	}
}
