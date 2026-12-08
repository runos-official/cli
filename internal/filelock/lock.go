// Package filelock serializes local operations across processes.
package filelock

import (
	"context"
	"errors"
	"time"
)

var errBusy = errors.New("file lock is held")

// Lock takes an exclusive lock on a path until the caller runs the release function.
// Use a stable path and keep the lock file in place between calls.
// An empty path disables locking.
func Lock(path string) (release func(), err error) {
	return LockContext(context.Background(), path)
}

// LockContext takes an exclusive lock and stops waiting when ctx ends.
func LockContext(ctx context.Context, path string) (release func(), err error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if path == "" {
		return func() {}, nil
	}
	return lock(ctx, path)
}

func waitForLock(ctx context.Context, acquire func() error) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := acquire(); !errors.Is(err, errBusy) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(10 * time.Millisecond):
		}
	}
}
