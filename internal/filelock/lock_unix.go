//go:build unix

package filelock

import (
	"context"
	"errors"
	"os"
	"syscall"
)

// lock takes an exclusive flock on path. Each call opens its own file
// description, so the lock also orders goroutines in one process.
func lock(ctx context.Context, path string, exclusive, wait bool) (func(), error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	flags := syscall.LOCK_SH
	if exclusive {
		flags = syscall.LOCK_EX
	}
	if !wait || ctx.Done() != nil {
		flags |= syscall.LOCK_NB
	}
	if err := acquireLock(ctx, wait, func() error {
		err := syscall.Flock(int(f.Fd()), flags)
		if flags&syscall.LOCK_NB != 0 && errors.Is(err, syscall.EWOULDBLOCK) {
			return errBusy
		}
		return err
	}); err != nil {
		f.Close()
		return nil, err
	}
	return func() { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN); f.Close() }, nil
}
