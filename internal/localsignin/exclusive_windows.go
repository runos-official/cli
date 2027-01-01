package localsignin

import "syscall"

// soExclusiveAddrUse is SO_EXCLUSIVEADDRUSE of Winsock, which package syscall does not name.
const soExclusiveAddrUse = ^syscall.SO_REUSEADDR

// exclusive keeps every other socket off the port. Go sets no option for that on Windows, and
// there another program can otherwise bind a port that has a listener.
func exclusive(_, _ string, c syscall.RawConn) error {
	var optionErr error
	if err := c.Control(func(fd uintptr) {
		optionErr = syscall.SetsockoptInt(syscall.Handle(fd), syscall.SOL_SOCKET, soExclusiveAddrUse, 1)
	}); err != nil {
		return err
	}
	return optionErr
}
