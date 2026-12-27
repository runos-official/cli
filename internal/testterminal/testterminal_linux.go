// Package testterminal gives a test a real terminal. Only tests import it. Linux provides one
// without adding a dependency to production builds.
package testterminal

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
	"golang.org/x/term"
)

// Open returns the two ends of a terminal: the one that a person holds, and the one that a
// program reads and writes.
func Open(t *testing.T) (master, slave *os.File) {
	t.Helper()
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { master.Close() })
	if err := unix.IoctlSetPointerInt(int(master.Fd()), unix.TIOCSPTLCK, 0); err != nil {
		t.Fatal(err)
	}
	number, err := unix.IoctlGetInt(int(master.Fd()), unix.TIOCGPTN)
	if err != nil {
		t.Fatal(err)
	}
	slave, err = os.OpenFile(fmt.Sprintf("/dev/pts/%d", number), os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { slave.Close() })
	if !term.IsTerminal(int(slave.Fd())) {
		t.Fatal("PTY slave is not a terminal")
	}
	return master, slave
}

// Record returns what run writes to a terminal. The terminal ends each line with a carriage
// return and a newline; Record gives the newline alone.
func Record(t *testing.T, run func(terminal *os.File)) string {
	t.Helper()
	master, slave := Open(t)
	var received bytes.Buffer
	done := make(chan struct{})
	// The read ends with an error when the last writer closes the terminal.
	go func() { _, _ = io.Copy(&received, master); close(done) }()
	run(slave)
	slave.Close()
	<-done
	return strings.ReplaceAll(received.String(), "\r\n", "\n")
}
