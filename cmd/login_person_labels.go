package cmd

import (
	"cmp"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/runos-official/cli/internal/output"
)

// The widest a person or an account is shown, and how much of an address a long name leaves.
const (
	labelWidth   = 60
	addressWidth = 40
)

/*
personLabel names a person: "Name (address)", or the one that exists, or the person id.

Another person chose the name and the address, so neither can act on the terminal or fill the line.
A long name is cut before the address is, because the address is what a person knows another
person by.
*/
func personLabel(name, email, personID string) string {
	name, email = shown(name), shown(email)
	if name == "" || email == "" {
		return clipped(cmp.Or(name, email, shown(personID)), labelWidth)
	}
	// The brackets and the space take three characters.
	room := labelWidth - 3
	name = clipped(name, room-min(utf8.RuneCountInString(email), addressWidth))
	return name + " (" + clipped(email, room-utf8.RuneCountInString(name)) + ")"
}

// accountLabel names an account as "Label (id)", or by the id alone when it has no label. The id
// stays, because commands take the id.
func accountLabel(accountID string, labels map[string]string) string {
	label := shown(labels[accountID])
	if label == "" {
		return accountID
	}
	return fmt.Sprintf("%s (%s)", clipped(label, labelWidth), accountID)
}

// shown is a value of the server as text that cannot act on the terminal.
func shown(value string) string {
	return output.Printable(strings.TrimSpace(value))
}

// clipped cuts text to at most width characters, and marks the cut.
func clipped(text string, width int) string {
	if utf8.RuneCountInString(text) <= width {
		return text
	}
	return string([]rune(text)[:width-3]) + "..."
}
