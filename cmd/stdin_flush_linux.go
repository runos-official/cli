package cmd

import (
	"os"

	"golang.org/x/sys/unix"
)

// discardTerminalInput drops what was typed at the terminal and not yet read. A file that is no
// terminal keeps its content.
func discardTerminalInput(f *os.File) {
	_ = unix.IoctlSetInt(int(f.Fd()), unix.TCFLSH, unix.TCIFLUSH)
}
