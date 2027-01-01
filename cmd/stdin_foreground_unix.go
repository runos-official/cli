//go:build unix

package cmd

import (
	"os"

	"golang.org/x/sys/unix"
)

// Reading the controlling terminal from a background job stops the process.
var stdinInForeground = func() bool {
	group, err := unix.IoctlGetInt(int(os.Stdin.Fd()), unix.TIOCGPGRP)
	return err == nil && group == unix.Getpgrp()
}
