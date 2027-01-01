package localsignin

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"runtime"
	"strings"
	"testing"
	"time"
)

// answerCode and otherCode are codes in the shape that the sign-in service sends.
const (
	answerCode = "Zm9yLXRoZS10ZXN0LW9ubHktYS1jb2RlLW5vLTAwMDE"
	otherCode  = "Zm9yLXRoZS10ZXN0LW9ubHktYS1jb2RlLW5vLTAwMDI"
)

// quick are limits for a test that does not wait for a browser.
var quick = limits{page: 20 * time.Millisecond, finish: 20 * time.Millisecond, read: 5 * time.Second, write: 10 * time.Second}

// patient are limits for a test in which the browser fetches the page: nothing ends by the clock.
var patient = limits{page: 20 * time.Second, finish: 20 * time.Second, read: 5 * time.Second, write: 30 * time.Second}

func open(t *testing.T, lim limits) (*Listener, Attempt) {
	t.Helper()
	attempt := NewAttempt()
	l, err := listen(attempt.State, lim)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(l.Close)
	return l, attempt
}

// send writes one request byte for byte as given, so that a test controls the target and the Host.
func send(t *testing.T, l *Listener, method, target, host string) (*http.Response, string) {
	t.Helper()
	conn, err := net.DialTimeout("tcp4", l.host, 10*time.Second)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(30 * time.Second))
	hostLine := ""
	if host != "" {
		hostLine = "Host: " + host + "\r\n"
	}
	if _, err := io.WriteString(conn, method+" "+target+" HTTP/1.1\r\n"+hostLine+"Connection: close\r\n\r\n"); err != nil {
		t.Fatalf("write: %v", err)
	}
	res, err := http.ReadResponse(bufio.NewReader(conn), &http.Request{Method: method})
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	return res, string(body)
}

func good(attempt Attempt, code string) string {
	return callbackPath + "?code=" + code + "&state=" + attempt.State.Reveal()
}

func waitFor(t *testing.T, l *Listener) Answer {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	answer, err := l.Wait(ctx)
	if err != nil {
		t.Fatalf("Wait: %v", err)
	}
	return answer
}

func TestTheListenerIsOnlyOnThisComputer(t *testing.T) {
	l, _ := open(t, quick)
	addr := l.ln.Addr().(*net.TCPAddr)
	if !addr.IP.Equal(net.IPv4(127, 0, 0, 1)) {
		t.Fatalf("the listener is on %s", addr.IP)
	}
	if want := "http://" + addr.String() + "/runos-cli/callback"; l.RedirectURI() != want {
		t.Fatalf("return address %q, want %q", l.RedirectURI(), want)
	}
	port := l.host[strings.LastIndex(l.host, ":")+1:]

	second := []string{l.host}
	// Windows and macOS let a wildcard bind stand beside a bind of one address. What that means for
	// the answer is the subject of TestTheAnswerReachesTheListenerBesideAWildcard.
	if runtime.GOOS == "linux" {
		second = append(second, "0.0.0.0:"+port)
	}
	for _, address := range second {
		if other, err := net.Listen("tcp4", address); err == nil {
			other.Close()
			t.Errorf("a second bind of %s succeeded", address)
		}
	}

	elsewhere := []string{net.JoinHostPort("::1", port)}
	addresses, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range addresses {
		if ip, ok := a.(*net.IPNet); ok && ip.IP.To4() != nil && !ip.IP.IsLoopback() {
			elsewhere = append(elsewhere, net.JoinHostPort(ip.IP.String(), port))
		}
	}
	for _, address := range elsewhere {
		if conn, err := net.DialTimeout("tcp", address, 2*time.Second); err == nil {
			conn.Close()
			t.Errorf("a connection to %s succeeded", address)
		}
	}
}

func TestARequestThatIsNoAnswerDoesNotEndTheWait(t *testing.T) {
	type request struct{ method, target, host string }
	tests := []struct {
		name string
		make func(l *Listener, state string) request
	}{
		{"another path", func(l *Listener, s string) request {
			return request{"GET", "/callback?code=" + otherCode + "&state=" + s, l.host}
		}},
		{"an extra slash", func(l *Listener, s string) request {
			return request{"GET", "/runos-cli//callback?code=" + otherCode + "&state=" + s, l.host}
		}},
		{"a slash at the end", func(l *Listener, s string) request {
			return request{"GET", "/runos-cli/callback/?code=" + otherCode + "&state=" + s, l.host}
		}},
		{"a percent encoding", func(l *Listener, s string) request {
			return request{"GET", "/runos-cli/c%61llback?code=" + otherCode + "&state=" + s, l.host}
		}},
		{"an absolute target", func(l *Listener, s string) request {
			return request{"GET", "http://" + l.host + "/runos-cli/callback?code=" + otherCode + "&state=" + s, l.host}
		}},
		{"POST", func(l *Listener, s string) request {
			return request{"POST", "/runos-cli/callback?code=" + otherCode + "&state=" + s, l.host}
		}},
		{"HEAD", func(l *Listener, s string) request {
			return request{"HEAD", "/runos-cli/callback?code=" + otherCode + "&state=" + s, l.host}
		}},
		{"OPTIONS", func(l *Listener, s string) request {
			return request{"OPTIONS", "/runos-cli/callback?code=" + otherCode + "&state=" + s, l.host}
		}},
		{"OPTIONS of the server", func(l *Listener, _ string) request { return request{"OPTIONS", "*", l.host} }},
		{"Host localhost", func(l *Listener, s string) request {
			return request{"GET", "/runos-cli/callback?code=" + otherCode + "&state=" + s, strings.Replace(l.host, "127.0.0.1", "localhost", 1)}
		}},
		{"Host without a port", func(l *Listener, s string) request {
			return request{"GET", "/runos-cli/callback?code=" + otherCode + "&state=" + s, "127.0.0.1"}
		}},
		{"Host with another port", func(l *Listener, s string) request {
			return request{"GET", "/runos-cli/callback?code=" + otherCode + "&state=" + s, "127.0.0.1:1"}
		}},
		{"a wrong state", func(l *Listener, _ string) request {
			return request{"GET", "/runos-cli/callback?code=" + otherCode + "&state=" + NewAttempt().State.Reveal(), l.host}
		}},
		{"no state", func(l *Listener, _ string) request {
			return request{"GET", "/runos-cli/callback?code=" + otherCode, l.host}
		}},
		{"two states", func(l *Listener, s string) request {
			return request{"GET", "/runos-cli/callback?code=" + otherCode + "&state=" + s + "&state=" + s, l.host}
		}},
		{"two codes", func(l *Listener, s string) request {
			return request{"GET", "/runos-cli/callback?code=" + otherCode + "&code=" + otherCode + "&state=" + s, l.host}
		}},
		{"an extra key", func(l *Listener, s string) request {
			return request{"GET", "/runos-cli/callback?code=" + otherCode + "&state=" + s + "&x=1", l.host}
		}},
		{"a code and an error", func(l *Listener, s string) request {
			return request{"GET", "/runos-cli/callback?code=" + otherCode + "&error=access_denied&state=" + s, l.host}
		}},
		{"another error", func(l *Listener, s string) request {
			return request{"GET", "/runos-cli/callback?error=server_error&state=" + s, l.host}
		}},
		{"a short code", func(l *Listener, s string) request {
			return request{"GET", "/runos-cli/callback?code=abc&state=" + s, l.host}
		}},
		{"a long code", func(l *Listener, s string) request {
			return request{"GET", "/runos-cli/callback?code=" + strings.Repeat("a", 257) + "&state=" + s, l.host}
		}},
		{"a code with another character", func(l *Listener, s string) request {
			return request{"GET", "/runos-cli/callback?code=" + otherCode + "%2E&state=" + s, l.host}
		}},
		{"a query with a semicolon", func(l *Listener, s string) request {
			return request{"GET", "/runos-cli/callback?code=" + otherCode + ";&state=" + s, l.host}
		}},
		{"a done page before an answer", func(l *Listener, _ string) request { return request{"GET", "/runos-cli/done", l.host} }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l, attempt := open(t, quick)
			bad := tt.make(l, attempt.State.Reveal())
			res, body := send(t, l, bad.method, bad.target, bad.host)
			if res.StatusCode != http.StatusNotFound || body != "" {
				t.Fatalf("status %d, body %q, want an empty 404", res.StatusCode, body)
			}
			res, _ = send(t, l, "GET", good(attempt, answerCode), l.host)
			if res.StatusCode != http.StatusSeeOther {
				t.Fatalf("the right answer got status %d", res.StatusCode)
			}
			if answer := waitFor(t, l); answer.Denied || answer.Code.Reveal() != answerCode {
				t.Fatalf("Wait gave another answer: denied=%v", answer.Denied)
			}
		})
	}
}

func TestTheFirstAnswerWins(t *testing.T) {
	l, attempt := open(t, quick)
	for _, step := range []struct {
		name, target string
		status       int
	}{
		{"first", good(attempt, answerCode), http.StatusSeeOther},
		{"the same again", good(attempt, answerCode), http.StatusSeeOther},
		{"another code", good(attempt, otherCode), http.StatusNotFound},
		{"a denial", callbackPath + "?error=access_denied&state=" + attempt.State.Reveal(), http.StatusNotFound},
	} {
		if res, _ := send(t, l, "GET", step.target, l.host); res.StatusCode != step.status {
			t.Errorf("%s: status %d, want %d", step.name, res.StatusCode, step.status)
		}
	}
	if answer := waitFor(t, l); answer.Denied || answer.Code.Reveal() != answerCode {
		t.Fatal("Wait did not give the first answer")
	}
}

func TestADenialEndsTheWait(t *testing.T) {
	l, attempt := open(t, quick)
	denial := callbackPath + "?error=access_denied&state="
	if res, _ := send(t, l, "GET", denial+NewAttempt().State.Reveal(), l.host); res.StatusCode != http.StatusNotFound {
		t.Fatalf("a denial with a wrong state got status %d", res.StatusCode)
	}
	if res, _ := send(t, l, "GET", denial+attempt.State.Reveal(), l.host); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("the denial got status %d", res.StatusCode)
	}
	if answer := waitFor(t, l); !answer.Denied || answer.Code.Reveal() != "" {
		t.Fatalf("Wait gave denied=%v", answer.Denied)
	}
}

// An accepted answer wins over a context that ended: the caller must not lose a code that the
// browser delivered.
func TestWaitGivesAnAcceptedAnswerAfterACancel(t *testing.T) {
	l, attempt := open(t, quick)
	send(t, l, "GET", good(attempt, answerCode), l.host)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for range 20 {
		answer, err := l.Wait(ctx)
		if err != nil || answer.Code.Reveal() != answerCode {
			t.Fatalf("Wait: %v", err)
		}
	}
}

// A request can be on its way when the wait ends. It must not deliver an answer after that.
func TestAClosedListenerAcceptsNoAnswer(t *testing.T) {
	l, _ := open(t, quick)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := l.Wait(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("Wait: %v", err)
	}
	if l.accept(Answer{Code: NewSecret(answerCode)}) {
		t.Error("the closed listener accepted an answer")
	}
	if _, err := l.Wait(context.Background()); !errors.Is(err, ErrClosed) {
		t.Errorf("Wait afterwards: %v", err)
	}
}

func refused(t *testing.T, l *Listener) {
	t.Helper()
	conn, err := net.DialTimeout("tcp4", l.host, 2*time.Second)
	if err == nil {
		conn.Close()
		t.Error("the port still accepts a connection")
	}
}

// noGoroutine waits until no goroutine is left that runs the code of one type.
func noGoroutine(t *testing.T, of string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	stacks := make([]byte, 1<<20)
	for {
		all := string(stacks[:runtime.Stack(stacks, true)])
		if !strings.Contains(all, of) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("a goroutine of %s is left:\n%s", of, all)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestTheListenerIsClosedAtTheEnd(t *testing.T) {
	answered := func(outcome Outcome, target func(Attempt) string) func(*testing.T, *Listener, Attempt) {
		return func(t *testing.T, l *Listener, attempt Attempt) {
			send(t, l, "GET", target(attempt), l.host)
			waitFor(t, l)
			l.Finish(outcome)
		}
	}
	code := func(a Attempt) string { return good(a, answerCode) }
	denial := func(a Attempt) string { return callbackPath + "?error=access_denied&state=" + a.State.Reveal() }
	ended := func(want error, ctx func() (context.Context, context.CancelFunc)) func(*testing.T, *Listener, Attempt) {
		return func(t *testing.T, l *Listener, _ Attempt) {
			c, cancel := ctx()
			defer cancel()
			if _, err := l.Wait(c); !errors.Is(err, want) {
				t.Fatalf("Wait: %v, want %v", err, want)
			}
		}
	}
	for _, tt := range []struct {
		name string
		end  func(*testing.T, *Listener, Attempt)
	}{
		{"success", answered(Redeemed, code)},
		{"failure", answered(Failed, code)},
		{"denial", answered(Denied, denial)},
		{"cancel", ended(context.Canceled, func() (context.Context, context.CancelFunc) {
			ctx, cancel := context.WithCancel(context.Background())
			time.AfterFunc(10*time.Millisecond, cancel)
			return ctx, cancel
		})},
		{"timeout", ended(context.DeadlineExceeded, func() (context.Context, context.CancelFunc) {
			return context.WithTimeout(context.Background(), 10*time.Millisecond)
		})},
		{"close during the wait", func(t *testing.T, l *Listener, _ Attempt) {
			time.AfterFunc(10*time.Millisecond, l.Close)
			if _, err := l.Wait(context.Background()); !errors.Is(err, ErrClosed) {
				t.Fatalf("Wait: %v", err)
			}
		}},
		{"an outcome without an answer", func(_ *testing.T, l *Listener, _ Attempt) { l.Finish(Failed) }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			l, attempt := open(t, quick)
			tt.end(t, l, attempt)
			refused(t, l)
			l.Close()
			l.Close()
			l.Finish(Failed)
			noGoroutine(t, "localsignin.(*Listener)")
		})
	}
}
