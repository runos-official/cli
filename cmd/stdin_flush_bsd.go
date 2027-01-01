//go:build !linux && !windows

package cmd

import (
	"os"

	"golang.org/x/sys/unix"
)

// discardTerminalInput drops what was typed at the terminal and not yet read. A file that is no
// terminal keeps its content.
func discardTerminalInput(f *os.File) {
	// TIOCFLUSH takes the queues to flush, and TCIFLUSH has the value of the input queue.
	_ = unix.IoctlSetPointerInt(int(f.Fd()), unix.TIOCFLUSH, unix.TCIFLUSH)
}
