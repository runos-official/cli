package cmd

import (
	"os"

	"golang.org/x/sys/windows"
)

// discardTerminalInput drops what was typed at the console and not yet read. A file that is no
// console keeps its content.
func discardTerminalInput(f *os.File) {
	_ = windows.FlushConsoleInputBuffer(windows.Handle(f.Fd()))
}
