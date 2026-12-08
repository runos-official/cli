//go:build windows

package filelock

import (
	"context"
	"errors"
	"os"

	"golang.org/x/sys/windows"
)

// lock takes an exclusive LockFileEx lock on path, the Windows form of
// the flock the unix build takes.
func lock(ctx context.Context, path string, exclusive, wait bool) (func(), error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	h := windows.Handle(f.Fd())
	ol := new(windows.Overlapped)
	var flags uint32
	if exclusive {
		flags = windows.LOCKFILE_EXCLUSIVE_LOCK
	}
	if !wait || ctx.Done() != nil {
		flags |= windows.LOCKFILE_FAIL_IMMEDIATELY
	}
	if err := acquireLock(ctx, wait, func() error {
		err := windows.LockFileEx(h, flags, 0, 1, 0, ol)
		if flags&windows.LOCKFILE_FAIL_IMMEDIATELY != 0 && errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
			return errBusy
		}
		return err
	}); err != nil {
		f.Close()
		return nil, err
	}
	return func() { _ = windows.UnlockFileEx(h, 0, 1, 0, ol); f.Close() }, nil
}
