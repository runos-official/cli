package cmd

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func (p *terminalProgram) typeLine(t *testing.T, text string) {
	t.Helper()
	if _, err := p.keyboard.WriteString(text); err != nil {
		t.Fatal(err)
	}
}

func TestChangeAtTerminal(t *testing.T) {
	binary := cursorGuardBinary(t)
	for _, tc := range []struct {
		name, first, next string
		late, other       bool
		exit              int
	}{
		{name: "during wait", first: "c\n"},
		{name: "after wait", late: true, first: "yes\n"},
		{name: "stop after wait", late: true, first: "\n", exit: 1},
		{name: "stop during wait", first: "\x03", exit: 1},
		{name: "stop during offer", late: true, first: "\x03", exit: 1},
		{name: "stop during poll", first: "c\n", next: "\x03", exit: 1},
		{name: "replace", first: "c\nc\nyes\n", other: true, next: "y\n"},
		{name: "keep", first: "c\nc\nyes\n", other: true, next: "\n", exit: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := &changeBrowser{}
			c := newFakeConductorWith(t, func(c *fakeConductor, next http.HandlerFunc) http.HandlerFunc {
				serve := browserIssuerWith(t, c, next, &b.localBrowser)
				return func(w http.ResponseWriter, r *http.Request) {
					switch r.URL.Path {
					case "/click":
						// The browser opened on another computer.
						w.WriteHeader(200)
					case "/device/authorize":
						rec := httptest.NewRecorder()
						serve(rec, r)
						body := strings.Replace(rec.Body.String(), `"expires_in":300`, `"expires_in":1`, 1)
						respondJSON(w, rec.Code, body)
					default:
						serve(w, r)
					}
				}
			})
			writeConfig(t, c.server.URL, "aaaaa", true)
			b.allowChange(t, c)
			if tc.other {
				c.signInPerson = "p_other"
			}
			before, creds := storedSignIn(t)
			p := startAtTerminal(t, binary, "", "login")
			p.await(t, changeOffer)
			if tc.late {
				p.await(t, "or press Enter to stop.")
				b.checkOutput(t, signInRun{})
			}
			p.typeLine(t, tc.first)
			if tc.next != "" {
				p.await(t, fakeUserCode)
				if tc.other {
					p.await(t, "[y/N] ")
				} else {
					p.await(t, "Waiting for authorization")
				}
				p.typeLine(t, tc.next)
			}
			if exit := p.end(t); exit != tc.exit {
				t.Fatalf("exit %d, want %d: %s", exit, tc.exit, p.screen.String())
			}
			b.checkOutput(t, signInRun{stdout: p.screen.String()})
			wantChange := strings.HasPrefix(tc.first, "c\n") || tc.first == "yes\n"
			if b.starts.Load() != 1 || b.redeems.Load() != 0 || (b.changes.Load() == 1) != wantChange {
				t.Error("unexpected local steps")
			}
			if tc.exit != 0 {
				if after, stored := storedSignIn(t); after != before || stored != creds {
					t.Error("sign-in changed")
				}
			} else if !strings.Contains(p.screen.String(), "Signed in as Bob Example") {
				t.Error("missing sign-in confirmation")
			}
		})
	}
}

func TestChangeBackgroundJob(t *testing.T) {
	binary := cursorGuardBinary(t)
	c := newFakeConductorWith(t, func(c *fakeConductor, next http.HandlerFunc) http.HandlerFunc {
		return browserIssuer(t, c, next)
	})
	writeConfig(t, c.server.URL, "aaaaa", true)
	p := startAtTerminal(t, "/bin/bash", "", "-c", `set -m
"$1" login &
wait $!`, "bash", binary)
	if exit := p.end(t); exit != 0 || strings.Contains(p.screen.String(), changeOffer) || !strings.Contains(p.screen.String(), "Signed in as") {
		t.Errorf("background login exit %d: %s", exit, p.screen.String())
	}
}
