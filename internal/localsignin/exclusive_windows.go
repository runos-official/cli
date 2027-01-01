package localsignin

import "syscall"

// soExclusiveAddrUse is SO_EXCLUSIVEADDRUSE of Winsock, which package syscall does not name.
const soExclusiveAddrUse = ^syscall.SO_REUSEADDR

// exclusive refuses every other bind of the same address and port, also one that asks for the reuse
// of the address. Go sets no option for that on Windows. Windows accepts a bind of every address
// beside it. The connections to 127.0.0.1 then still reach this listener.
func exclusive(_, _ string, c syscall.RawConn) error {
	var optionErr error
	if err := c.Control(func(fd uintptr) {
		optionErr = syscall.SetsockoptInt(syscall.Handle(fd), syscall.SOL_SOCKET, soExclusiveAddrUse, 1)
	}); err != nil {
		return err
	}
	return optionErr
}
