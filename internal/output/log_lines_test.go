package output

import "testing"

func TestPlainText(t *testing.T) {
	for _, tc := range []struct{ name, text, want string }{
		{"text", "started äöü 日本 \U0001F469\u200d\U0001F4BB", "started äöü 日本 \U0001F469\u200d\U0001F4BB"},
		{"tab and newline", "a\tb\nc", "a\tb\nc"},
		{"carriage return", "10%\r20%", `10%\r20%`},
		{"Windows line end", "ready\r", "ready"},
		{"Windows line ends", "one\r\ntwo\r\n", "one\ntwo\n"},
		{"colour", "\x1b[1;31mred\x1b[0m", "\x1b[1;31mred\x1b[0m\x1b[0m"},
		{"colour without an end", "\x1b[38:5:208morange", "\x1b[38:5:208morange\x1b[0m"},
		{"other sequences", "a\x1b[2Kb\x1b[1;1Hc\x1b]0;t\ad\x1bce\x1b", `a\x1b[2Kb\x1b[1;1Hc\x1b]0;t\ad\x1bce\x1b`},
		{"colour code that does not end", "a\x1b[31", `a\x1b[31`},
		{"one-byte controls", "a\bb\x00c\x7fd\u009b2Ke", `a\bb\x00c\x7fd\u009b2Ke`},
		{"bytes that are no text", "a\x9b2Kb\xffc", `a\x9b2Kb\xffc`},
		{"the sign for an unknown character", "a\ufffdb", "a\ufffdb"},
		{"direction marks", "a\u202eb\u2066c", `a\u202eb\u2066c`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := plainText(tc.text); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}
