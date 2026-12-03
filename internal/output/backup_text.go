package output

import (
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode"
)

// Printable returns a server value as text that cannot act on the terminal. A value with a
// character that does not print comes back quoted and escaped. An object name in a bucket can
// hold any byte, and RunOS lists the names that it did not write.
func Printable(value string) string {
	if strings.IndexFunc(value, func(r rune) bool { return !unicode.IsPrint(r) }) < 0 {
		return value
	}
	return strconv.Quote(value)
}

// reasonText renders a reason sentence beside its code. A reason is shown with its sentence
// when the server gives one, and as the code otherwise.
func reasonText(reason, code string) string {
	switch {
	case reason == "":
		return Printable(code)
	case code == "":
		return Printable(reason)
	}
	return Printable(reason) + " [" + Printable(code) + "]"
}

// writeBackupField writes one labelled line of a backup block. An empty value writes nothing.
func writeBackupField(w io.Writer, label, value string) {
	if value != "" {
		fmt.Fprintf(w, "  %-13s%s\n", label+":", value)
	}
}

func yesNo(value bool) string {
	if value {
		return "yes"
	}
	return "no"
}
