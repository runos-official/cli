package output

import (
	"os"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/manifest"
	"github.com/runos-official/cli/internal/testterminal"
)

const styledValue = `one\rtwo\u001b[2Kthree`

func onTerminal(t *testing.T, run func()) string {
	t.Helper()
	return testterminal.Record(t, func(terminal *os.File) {
		previous := os.Stdout
		os.Stdout = terminal
		defer func() { os.Stdout = previous }()
		run()
	})
}

func TestValuesOnATerminalArePlainText(t *testing.T) {
	object := func(fields ...string) *manifest.Output {
		definition := &manifest.Output{Type: "object"}
		for _, name := range fields {
			definition.Fields = append(definition.Fields, manifest.OutputField{Name: name})
		}
		return definition
	}
	list := object("id", "note")
	list.Type = "array"
	for _, tc := range []struct {
		name, body string
		definition *manifest.Output
	}{
		{"a value", `{"error":"` + styledValue + `"}`, object("error")},
		{"a list of lines", `{"logs":["` + styledValue + `"]}`, object("logs")},
		{"rows of an object", `{"logs":[{"line":"` + styledValue + `"}]}`, object("logs")},
		{"an object in an object", `{"last":{"error":"` + styledValue + `"}}`, object("last")},
		{"a table", `[{"id":"a1","note":"` + styledValue + `"}]`, list},
		{"a teardown outcome", `{"teardown":{"id":"t1","aid":"a1","cid":"c1","nid":"n1","name":"","jobId":"j1",` +
			`"operationKind":"cluster_reset","acknowledgementApplicable":true,"state":"unknown","acceptanceState":"accepted",` +
			`"reasonCode":"x","reason":"` + styledValue + `","remedy":"","requestedAt":"2026-01-02T03:04:05Z",` +
			`"dispatchedAt":null,"resolvedAt":null,"updatedAt":"2026-01-02T03:04:05Z",` +
			`"trackingDeadlineAt":"2026-01-02T03:05:05Z","providerState":"not_requested","providerReason":"","providerRemedy":""}}`, object("teardown")},
		{"a name", `{"` + styledValue + `":"x"}`, object()},
		{"a name in an object", `{"last":{"` + styledValue + `":"x"}}`, object("last")},
		{"a name of rows in an object", `{"logs":[{"note":"x","` + styledValue + `":"y"}]}`, object("logs")},
		{"a name of a column", `[{"id":"a1","` + styledValue + `":"x"}]`, list},
		{"an answer without a definition", "one\rtwo\x1b[2Kthree", nil},
		{"an answer that is no object", "one\rtwo\x1b[2Kthree", object("error")},
		{"an answer that is no list", "one\rtwo\x1b[2Kthree", list},
		{"an answer of another type", "one\rtwo\x1b[2Kthree", &manifest.Output{Type: "text"}},
		{"entries of a log", `[{"timestamp":"t1","message":"` + styledValue + `"}]`, list},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := onTerminal(t, func() {
				if err := NewFormatter(false).Format([]byte(tc.body), tc.definition); err != nil {
					t.Error(err)
				}
			})
			if !strings.Contains(strings.ToLower(got), `one\rtwo\x1b[2kthree`) || strings.ContainsAny(got, "\r\x1b") {
				t.Errorf("got %q", got)
			}
		})
	}
}

func TestNodeTextsOnATerminalArePlainText(t *testing.T) {
	const text, want = "one\rtwo\x1b[2Kthree", `one\rtwo\x1b[2Kthree`
	if got := onTerminal(t, func() { os.Stdout.WriteString(maintenanceValue(text)) }); got != want {
		t.Errorf("maintenance: got %q, want %q", got, want)
	}
	got := onTerminal(t, func() { writeTeardownField(os.Stdout, "Reason", text) })
	if want := "Reason: " + want + "\n"; got != want {
		t.Errorf("teardown: got %q, want %q", got, want)
	}
	got = onTerminal(t, func() {
		RenderTeardowns(os.Stdout, []byte(`{"teardowns":[],"teardownReadError":"`+styledValue+`","teardownRead":{"aid":"a","cid":"c","jobId":"j"}}`))
	})
	if want := "unavailable: " + want + "\n"; !strings.Contains(got, want) {
		t.Errorf("teardown outcomes that cannot be read: no %q in %q", want, got)
	}
}

func TestACutCellHoldsNoHalfColour(t *testing.T) {
	long := strings.Repeat("x", maxTextCellWidth-6)
	got := onTerminal(t, func() {
		body := `[{"id":"a1","note":"` + long + `\u001b[38:5:208m` + long + `"}]`
		definition := &manifest.Output{Type: "array", Fields: []manifest.OutputField{{Name: "id"}, {Name: "note"}}}
		if err := NewFormatter(false).Format([]byte(body), definition); err != nil {
			t.Error(err)
		}
	})
	if !strings.Contains(got, long+`\x1b[3...`) {
		t.Errorf("got %q", got)
	}
}
