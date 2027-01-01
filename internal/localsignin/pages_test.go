package localsignin

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

var outcomeTexts = map[Outcome]string{
	Redeemed: "Go back to your terminal. You can close this page.",
	Failed:   "The sign-in did not finish. Your terminal shows what went wrong.",
	Denied:   "You did not approve this sign-in. Go back to your terminal.",
}

func secured(t *testing.T, res *http.Response) {
	t.Helper()
	for name, want := range map[string]string{
		"Cache-Control":          "no-store",
		"Referrer-Policy":        "no-referrer",
		"X-Content-Type-Options": "nosniff",
		"X-Frame-Options":        "DENY",
	} {
		if got := res.Header.Get(name); got != want {
			t.Errorf("status %d: %s = %q, want %q", res.StatusCode, name, got, want)
		}
	}
	policy := res.Header.Get("Content-Security-Policy")
	for _, want := range []string{"default-src 'none'", "style-src 'sha256-", "frame-ancestors 'none'"} {
		if !strings.Contains(policy, want) {
			t.Errorf("status %d: the content policy %q holds no %q", res.StatusCode, policy, want)
		}
	}
}

func TestTheBrowserEndsOnAPageThatFollowsTheOutcome(t *testing.T) {
	for outcome, text := range outcomeTexts {
		t.Run(text, func(t *testing.T) {
			l, attempt := open(t, patient)
			target := good(attempt, answerCode)
			if outcome == Denied {
				target = callbackPath + "?error=access_denied&state=" + attempt.State.Reveal()
			}
			type page struct {
				res  *http.Response
				body string
				err  error
			}
			got := make(chan page, 1)
			go func() {
				res, err := (&http.Client{Timeout: 30 * time.Second}).Get("http://" + l.host + target) // no CLI user agent: a browser
				if err != nil {
					got <- page{err: err}
					return
				}
				body, err := io.ReadAll(res.Body)
				res.Body.Close()
				got <- page{res, string(body), err}
			}()
			waitFor(t, l)
			began := time.Now()
			l.Finish(outcome)
			if waited := time.Since(began); waited > patient.finish/2 {
				t.Errorf("Finish waited %v although the browser had the page", waited)
			}
			p := <-got
			if p.err != nil {
				t.Fatal(p.err)
			}
			final := p.res.Request.URL
			if final.Path != "/runos-cli/done" || final.RawQuery != "" || final.Fragment != "" {
				t.Errorf("the final address is %s", final)
			}
			if !strings.Contains(p.body, text) {
				t.Errorf("the page does not say %q:\n%s", text, p.body)
			}
			for other, otherText := range outcomeTexts {
				if other != outcome && strings.Contains(p.body, otherText) {
					t.Errorf("the page also says %q", otherText)
				}
			}
			if strings.Contains(p.body, answerCode) || strings.Contains(p.body, attempt.State.Reveal()) {
				t.Error("the page holds the code or the state")
			}
			secured(t, p.res)
		})
	}
}

func TestThePageLoadsAgainUntilTheOutcomeIsKnown(t *testing.T) {
	lim := patient
	lim.page = 10 * time.Millisecond
	l, attempt := open(t, lim)

	res, _ := send(t, l, "GET", good(attempt, answerCode), l.host)
	secured(t, res)
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/runos-cli/done" {
		t.Fatalf("status %d, Location %q", res.StatusCode, res.Header.Get("Location"))
	}
	res, body := send(t, l, "GET", "/runos-cli/done", l.host)
	secured(t, res)
	if !strings.Contains(body, "Finishing the sign-in") || !strings.Contains(body, `http-equiv="refresh" content="1"`) {
		t.Fatalf("the page without an outcome:\n%s", body)
	}
	if strings.Contains(body, "<script") {
		t.Error("the page needs a script")
	}

	waitFor(t, l)
	finished := make(chan struct{})
	go func() { l.Finish(Redeemed); close(finished) }()
	<-l.decided
	res, body = send(t, l, "GET", "/runos-cli/done", l.host)
	secured(t, res)
	if !strings.Contains(body, outcomeTexts[Redeemed]) || strings.Contains(body, "refresh") {
		t.Fatalf("the page with an outcome:\n%s", body)
	}
	select {
	case <-finished:
	case <-time.After(10 * time.Second):
		t.Fatal("Finish did not return after the browser had the final page")
	}
	refused(t, l)
	noGoroutine(t, "localsignin.(*Listener)")
}

// One request for the last page waits for the outcome, so a quick redemption needs no second load.
func TestARequestForTheLastPageWaitsForTheOutcome(t *testing.T) {
	l, attempt := open(t, patient)
	send(t, l, "GET", good(attempt, answerCode), l.host)
	waitFor(t, l)
	body := make(chan string, 1)
	go func() {
		res, err := (&http.Client{Timeout: 30 * time.Second}).Get("http://" + l.host + "/runos-cli/done") // no CLI user agent: a browser
		if err != nil {
			body <- err.Error()
			return
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		body <- string(b)
	}()
	// Time for the request to arrive. A late one gets the same page.
	select {
	case early := <-body:
		t.Fatalf("the page came before the outcome:\n%s", early)
	case <-time.After(200 * time.Millisecond):
	}
	l.Finish(Failed)
	if got := <-body; !strings.Contains(got, outcomeTexts[Failed]) {
		t.Fatalf("the page:\n%s", got)
	}
}

// A browser that closed the page never fetches the result. The terminal must not hang.
func TestFinishDoesNotWaitForABrowserThatLeft(t *testing.T) {
	l, attempt := open(t, quick)
	send(t, l, "GET", good(attempt, answerCode), l.host)
	waitFor(t, l)
	l.Finish(Redeemed)
	refused(t, l)
}

func TestOnlyTheRightHostGetsTheDonePage(t *testing.T) {
	l, attempt := open(t, quick)
	send(t, l, "GET", good(attempt, answerCode), l.host)
	for _, request := range []struct{ method, target, host string }{
		{"GET", "/runos-cli/done", "localhost"},
		{"POST", "/runos-cli/done", l.host},
		{"GET", "/runos-cli/done?x=1", l.host},
	} {
		res, body := send(t, l, request.method, request.target, request.host)
		if res.StatusCode != http.StatusNotFound || body != "" {
			t.Errorf("%s %s with Host %s: status %d, body %q", request.method, request.target, request.host, res.StatusCode, body)
		}
		secured(t, res)
	}
}
