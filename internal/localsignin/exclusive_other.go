//go:build !windows

package localsignin

import "syscall"

// exclusive is nil: with the options that Go sets, Linux and macOS refuse a second bind of the same
// address and port. macOS accepts a bind of every address beside it. The connections to 127.0.0.1
// then still reach this listener.
var exclusive func(network, address string, c syscall.RawConn) error
