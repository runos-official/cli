package localsignin

import (
	"context"
	"net"
	"syscall"
	"testing"
)

// Windows lets a second socket take a port when that socket asks for the reuse of the address,
// unless the first one holds the port alone.
func TestNoOtherProgramTakesThePort(t *testing.T) {
	l, _ := open(t, quick)
	var optionErr error
	reuse := net.ListenConfig{Control: func(_, _ string, c syscall.RawConn) error {
		return c.Control(func(fd uintptr) {
			optionErr = syscall.SetsockoptInt(syscall.Handle(fd), syscall.SOL_SOCKET, syscall.SO_REUSEADDR, 1)
		})
	}}
	other, err := reuse.Listen(context.Background(), "tcp4", l.host)
	if optionErr != nil {
		t.Fatalf("setsockopt: %v", optionErr)
	}
	if err == nil {
		other.Close()
		t.Fatal("a second socket with SO_REUSEADDR took the port")
	}
}
