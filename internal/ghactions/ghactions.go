// Package ghactions writes the workflow commands of a GitHub Actions
// runner. The runner reads every output line that starts with `::` as a
// command, so a text that comes from a server is escaped first.
package ghactions

import (
	"fmt"
	"io"
	"os"
	"strings"
)

// Active reports whether this process runs in a GitHub Actions job.
func Active() bool { return os.Getenv("GITHUB_ACTIONS") == "true" }

var escaper = strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A")

// Annotate writes one annotation (`error`, `warning` or `notice`) to w.
// The message stays on one line, so nothing in it can start a command.
func Annotate(w io.Writer, level, message string) {
	fmt.Fprintf(w, "::%s::%s\n", level, escaper.Replace(message))
}
