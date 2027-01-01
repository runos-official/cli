package cmd

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/runos-official/cli/internal/localsignin"
)

const changeOffer = "Type c and press Enter to get a code"

// The fake accepts the code on its first poll. The local fixture checks the
// change proof against the key and device code of the original request.
type changeBrowser struct {
	localBrowser
	changes atomic.Int32
}

func (b *changeBrowser) allowChange(t *testing.T, c *fakeConductor) {
	t.Helper()
	signInWithoutWaiting(t, c.server.URL, c.server.URL)
	b.fixture.CodeRequest = func(string) any {
		b.changes.Add(1)
		b.checkOutput(t, signInRun{})
		return map[string]any{"device_code": "replacement", "user_code": fakeUserCode,
			"verification_uri": c.server.URL + "/device", "expires_in": 300, "interval": 5}
	}
}

func TestChangeToCode(t *testing.T) {
	for _, sc := range signInCommands() {
		t.Run(sc.name, func(t *testing.T) {
			b := &changeBrowser{}
			c, d := localSetup(t, sc, sc.name == "vpn up", &b.localBrowser)
			if sc.name == "account switch" {
				c.newMemberships = []string{"zzzzz"}
			}
			b.allowChange(t, c)
			typeAtTerminal(t, &typed{text: "other\n C \n"})
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			sc.command.SetContext(ctx)
			defer sc.command.SetContext(context.Background())
			var callback string
			run := runWithBrowser(t, sc, d, func(address string) error {
				var err error
				callback, err = b.click(address)
				if sc.name == "login" {
					b.fixture.ActAsOldReplica(2)
				}
				return err
			})
			b.checkOutput(t, run)
			if run.err != nil || len(run.opened) != 1 || b.starts.Load() != 1 || b.changes.Load() != 1 || b.redeems.Load() != 0 {
				t.Fatalf("login %v, opened %d, starts %d, changes %d, redeems %d", run.err, len(run.opened), b.starts.Load(), b.changes.Load(), b.redeems.Load())
			}
			out := run.stdout + run.stderr
			if strings.Count(out, changeOffer) != 2 || !strings.Contains(out, fakeUserCode) || !strings.Contains(out, c.server.URL+"/device\n") {
				t.Error(out)
			}
			if res, err := http.Get(callback); err == nil {
				res.Body.Close()
				t.Error("late answer reached the listener")
			}
		})
	}
}

func TestChangeRefusal(t *testing.T) {
	for _, tc := range []struct{ reason, body, want string }{
		{"redeemed", `{"error":"invalid_grant","reason":"redeemed"}`, "can no longer change to a code"},
		{"changed", `{"error":"invalid_grant","reason":"changed_to_code"}`, "can no longer change to a code"},
		{"expired", `{"error":"invalid_grant","reason":"ended"}`, "can no longer change to a code"},
		{"denied", `{"error":"access_denied","reason":"denied"}`, "denied in the browser"},
		{"unusable", `{}`, "cannot use"},
	} {
		t.Run(tc.reason, func(t *testing.T) {
			sc := signInCommands()[0]
			b := &changeBrowser{}
			c, d := localSetup(t, sc, true, &b.localBrowser)
			b.allowChange(t, c)
			before, creds := storedSignIn(t)
			var calls atomic.Int32
			b.change = func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				b.checkOutput(t, signInRun{})
				status := http.StatusBadRequest
				if tc.reason == "unusable" {
					status = http.StatusOK
				}
				respondJSON(w, status, tc.body)
			}
			typeAtTerminal(t, &typed{text: "c\n"})
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			sc.command.SetContext(ctx)
			defer sc.command.SetContext(context.Background())
			run := runWithBrowser(t, sc, d, func(string) error { return nil })
			if run.err == nil || !strings.Contains(run.err.Error(), tc.want) || tc.reason != "denied" && !strings.Contains(run.err.Error(), "runos login --no-browser") {
				t.Errorf("login %v, want %s", run.err, tc.want)
			}
			if calls.Load() != 1 || b.starts.Load() != 1 || b.changes.Load() != 0 || b.redeems.Load() != 0 || strings.Contains(run.stdout+run.stderr, fakeUserCode) {
				t.Error("unexpected request or code")
			}
			if after, stored := storedSignIn(t); after != before || stored != creds {
				t.Error("sign-in changed")
			}
		})
	}
}

func TestChangeSecondOffer(t *testing.T) {
	for _, tc := range []struct {
		line string
		want bool
	}{
		{"c\n", true}, {"y\n", true}, {"YES\n", true}, {"\n", false}, {"no\n", false}, {"other\n", false}, {"", false},
	} {
		t.Run(tc.line, func(t *testing.T) {
			lines := newLineReader(strings.NewReader(tc.line), func() {})
			if got := offerAfterWait(context.Background(), time.Now().Add(time.Minute), lines, io.Discard); got != tc.want {
				t.Errorf("change %v, want %v", got, tc.want)
			}
		})
	}
	source, writer := io.Pipe()
	defer writer.Close()
	lines := newLineReader(source, func() {})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if offerAfterWait(ctx, time.Now().Add(20*time.Millisecond), lines, io.Discard) || ctx.Err() != nil {
		t.Error("the offer did not end with the change window")
	}
}

func TestChangeOfferOnlyForTerminal(t *testing.T) {
	for _, mode := range []string{"json", "pipe", "background"} {
		t.Run(mode, func(t *testing.T) {
			sc := signInCommands()[0]
			b := &localBrowser{}
			_, d := localSetup(t, sc, false, b)
			typeAtTerminal(t, &typed{before: func() { t.Error("read stdin") }})
			setStdinTerminal(t, mode != "pipe")
			if mode == "background" {
				setForeground(t, false)
			}
			var flags []string
			if mode == "json" {
				flags = append(flags, "json")
			}
			run := runWithBrowser(t, sc, d, func(address string) error { return b.approve(t, address) }, flags...)
			if run.err != nil || strings.Contains(run.stdout+run.stderr, changeOffer) {
				t.Errorf("login %v, output %s", run.err, run.stdout+run.stderr)
			}
		})
	}
}

func setForeground(t *testing.T, foreground bool) {
	t.Helper()
	old := stdinInForeground
	stdinInForeground = func() bool { return foreground }
	t.Cleanup(func() { stdinInForeground = old })
}

func TestBrowserWinsChange(t *testing.T) {
	sc := signInCommands()[0]
	b := &changeBrowser{}
	c, d := localSetup(t, sc, false, &b.localBrowser)
	b.allowChange(t, c)
	typeAtTerminal(t, &typed{text: "c\n"})
	run := runWithBrowser(t, sc, d, func(address string) error {
		callback, err := b.click(address)
		if err != nil {
			return err
		}
		return sendAnswer(callback)
	})
	if run.err != nil || b.redeems.Load() != 1 || b.changes.Load() != 0 {
		t.Fatalf("login %v, redeems %d, changes %d", run.err, b.redeems.Load(), b.changes.Load())
	}
}

func sendAnswer(callback string) error {
	client := &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	res, err := client.Get(callback)
	if err != nil {
		return err
	}
	res.Body.Close()
	if res.StatusCode != http.StatusSeeOther {
		return errors.New("browser answer refused")
	}
	return nil
}

func TestChangeRace(t *testing.T) {
	setForeground(t, true)
	for i := 0; i < 200; i++ {
		attempt := localsignin.NewAttempt()
		listener, err := localsignin.Listen(attempt.State)
		if err != nil {
			t.Fatal(err)
		}
		callback := listener.RedirectURI() + "?state=" + attempt.State.Reveal() + "&code=abcdefghijklmnop"
		sent := make(chan error, 1)
		lines := newLineReader(&typed{before: func() {
			go func() { sent <- sendAnswer(callback) }()
		}, text: "c\n"}, func() {})
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		answer, change, err := waitForApproval(ctx, listener, lines, io.Discard, &browserWatch{})
		cancel()
		listener.Close()
		browserErr := <-sent
		if err != nil || change == (answer.Code.Reveal() != "") || (browserErr == nil && change) {
			t.Fatalf("wait %v, change %v, browser %v", err, change, browserErr)
		}
	}
}
