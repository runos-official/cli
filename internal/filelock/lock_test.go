package filelock

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestLockContextStopsWaitingWithoutTakingTheLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.lock")
	release, err := Lock(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(release)

	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		unlock, err := LockContext(ctx, path)
		if unlock != nil {
			unlock()
		}
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("contended lock returned %v, want deadline exceeded", err)
		}
	case <-time.After(time.Second):
		t.Fatal("contended lock outlasted its context")
	}
}

func TestTrySharedDistinguishesReadersFromPublisher(t *testing.T) {
	path := filepath.Join(t.TempDir(), "publication.lock")
	publisher, err := Lock(path)
	if err != nil {
		t.Fatal(err)
	}
	reader, err := TryShared(path)
	publisher()
	if err != nil || reader != nil {
		t.Fatal("a reader acquired the lock during publication")
	}
	first, err := TryShared(path)
	if err != nil || first == nil {
		t.Fatalf("first reader could not acquire the shared lock: %v", err)
	}
	defer first()
	second, err := TryShared(path)
	if err != nil || second == nil {
		t.Fatalf("second reader could not join the shared lock: %v", err)
	}
	defer second()
}
