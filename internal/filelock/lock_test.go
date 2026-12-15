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
