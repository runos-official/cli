package dynacmd

import (
	"os"
	"testing"

	"github.com/runos-official/cli/internal/testterminal"
)

const (
	styledLog = "one\rtwo\x1b[2Kthree \x1b[31mred\x1b[0m \x1b[32mgreen\tend"
	plainLog  = `one\rtwo\x1b[2Kthree ` + "\x1b[31mred\x1b[0m \x1b[32mgreen\tend\x1b[0m"
)

func onTerminal(t *testing.T, run func()) string {
	t.Helper()
	return testterminal.Record(t, func(terminal *os.File) {
		previousOut, previousErr := os.Stdout, os.Stderr
		os.Stdout, os.Stderr = terminal, terminal
		defer func() { os.Stdout, os.Stderr = previousOut, previousErr }()
		run()
	})
}

func TestPodLogsOnATerminalArePlainText(t *testing.T) {
	got := onTerminal(t, func() {
		runPodLogs(t, false, true,
			logAnswer(logEntry(1, "web-1", "main", styledLog)),
			logAnswer(logEntry(2, "web-1", "main", styledLog+"\r")),
			logAnswer(logNotice(3, "app1", "a\rb")),
		)
	})
	want := "2026-01-02T03:04:01Z [web-1] " + plainLog + "\n" +
		"2026-01-02T03:04:02Z [web-1] " + plainLog + "\n" +
		`a\rb` + "\n"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestPodLogsInAPipeStayAsTheyAre(t *testing.T) {
	read := captureCombined(t)
	runPodLogs(t, false, true,
		logAnswer(logEntry(1, "web-1", "main", styledLog)),
		logAnswer(logEntry(2, "web-1", "main", styledLog)),
	)
	want := "2026-01-02T03:04:01Z [web-1] " + styledLog + "\n2026-01-02T03:04:02Z [web-1] " + styledLog + "\n"
	if got := read(); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
