package output

import (
	"fmt"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/term"
)

const (
	escape     = '\x1b'
	colorReset = "\x1b[0m"
)

var colorCode = regexp.MustCompile(`^\x1b\[[0-9;:]*m`)

// PrintLogEntries prints each log entry on its own line as
// `<timestamp> [<pod>] <message>`. Container name is dropped from the
// default render to keep lines short; `--json` exposes the full
// structure for tooling that needs it.
func PrintLogEntries(items []map[string]any) {
	for _, it := range items {
		line := formatValue(it["timestamp"])
		if pod := formatValue(it["podName"]); pod != "" {
			line += " [" + pod + "]"
		}
		fmt.Println(LogText(os.Stdout, line+" "+formatValue(it["message"])))
	}
}

// LogText returns a text of an app, a build or a node as w shows it: plain text on a terminal,
// and the text as it is in a file or a pipe.
func LogText(w io.Writer, text string) string {
	if file, ok := w.(*os.File); ok && term.IsTerminal(int(file.Fd())) {
		return plainText(text)
	}
	return text
}

// PlainStderr is stderr for the error lines of a command, which can hold such a text.
type PlainStderr struct{}

func (PlainStderr) Write(p []byte) (int, error) {
	if _, err := io.WriteString(os.Stderr, LogText(os.Stderr, string(p))); err != nil {
		return 0, err
	}
	return len(p), nil
}

// plainText keeps colours, tabs and newlines and writes every other control character out, for
// example as \r, also a byte that is no text. A colour ends with the text. The carriage return of
// a Windows line end is left out.
func plainText(text string) string {
	text = strings.TrimRight(strings.ReplaceAll(text, "\r\n", "\n"), "\r")
	var out strings.Builder
	colored := false
	for len(text) > 0 {
		r, size := utf8.DecodeRuneInString(text)
		if r == escape {
			if code := colorCode.FindString(text); code != "" {
				colored = true
				out.WriteString(code)
				text = text[len(code):]
				continue
			}
		}
		if r == utf8.RuneError && size == 1 {
			fmt.Fprintf(&out, `\x%02x`, text[0])
		} else if r != '\t' && r != '\n' && (unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r)) {
			out.WriteString(strings.Trim(strconv.QuoteRuneToASCII(r), "'"))
		} else {
			out.WriteString(text[:size])
		}
		text = text[size:]
	}
	if colored {
		out.WriteString(colorReset)
	}
	return out.String()
}
