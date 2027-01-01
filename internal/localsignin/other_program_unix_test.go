//go:build !windows

package localsignin

import (
	"syscall"

	"golang.org/x/sys/unix"
)

// shared lets a socket ask for a port that another socket uses. Go sets SO_REUSEADDR by itself here.
func shared(_, _ string, c syscall.RawConn) error {
	var optionErr error
	if err := c.Control(func(fd uintptr) {
		optionErr = unix.SetsockoptInt(int(fd), unix.SOL_SOCKET, unix.SO_REUSEPORT, 1)
	}); err != nil {
		return err
	}
	return optionErr
}
