//go:build !windows

package localsignin

import "syscall"

// exclusive is nil: on Linux and macOS a second bind of a port that has a listener fails with the
// options that Go sets.
var exclusive func(network, address string, c syscall.RawConn) error
