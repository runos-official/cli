package localsignin

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"sync"
	"time"
)

const (
	callbackPath = "/runos-cli/callback"
	donePath     = "/runos-cli/done"
)

// ErrClosed means that the listener was closed before an answer came.
var ErrClosed = errors.New("the return address on this computer is closed")

// limits are the waits of a listener. A test shortens them.
type limits struct {
	page        time.Duration // how long one request for the last page waits for the outcome
	finish      time.Duration // how long Finish waits for the browser to take the last page
	read, write time.Duration // the limits of the server for one request
}

var defaultLimits = limits{page: 2 * time.Second, finish: 3 * time.Second, read: 5 * time.Second, write: 10 * time.Second}

// Listener is the return address of one sign-in: a port on 127.0.0.1 that this process holds alone.
type Listener struct {
	host   string // 127.0.0.1:<port>, and the only Host that a request may name
	state  Secret
	limits limits
	ln     net.Listener
	srv    *http.Server

	got     chan struct{} // closed with the first answer
	decided chan struct{} // closed when Finish gave the outcome
	served  chan struct{} // closed when the browser got the last page
	done    chan struct{} // closed with the listener
	serve   sync.Once

	mu       sync.Mutex // one lock for the close and for the acceptance of an answer
	answer   *Answer
	outcome  Outcome
	closed   bool
	serveErr error
}

// Listen opens a free port on 127.0.0.1 and waits there for the answer that repeats state.
// The caller closes the listener.
func Listen(state Secret) (*Listener, error) { return listen(state, defaultLimits) }

func listen(state Secret, lim limits) (*Listener, error) {
	config := net.ListenConfig{Control: exclusive}
	ln, err := config.Listen(context.Background(), "tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("could not open a port on this computer: %w", err)
	}
	l := &Listener{
		host: ln.Addr().String(), state: state, limits: lim, ln: ln,
		got: make(chan struct{}), decided: make(chan struct{}), served: make(chan struct{}), done: make(chan struct{}),
	}
	l.srv = &http.Server{
		Handler:     http.HandlerFunc(l.handle),
		ReadTimeout: lim.read, WriteTimeout: lim.write,
		// A browser sends the cookies of every program on 127.0.0.1 to each port, so the limit
		// is not smaller.
		MaxHeaderBytes:               64 << 10,
		DisableGeneralOptionsHandler: true,
		// The server would log parts of a request, and a request holds the code and the state.
		ErrorLog: log.New(io.Discard, "", 0),
	}
	l.srv.SetKeepAlivesEnabled(false)
	go l.run()
	return l, nil
}

func (l *Listener) run() {
	err := l.srv.Serve(l.ln)
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.closed {
		l.serveErr = err
		l.closeLocked()
	}
}

// RedirectURI is the address that the browser returns to.
func (l *Listener) RedirectURI() string { return "http://" + l.host + callbackPath }

/*
Wait returns the answer of the browser. When ctx ends first, Wait closes the listener and returns
the error of ctx.

An answer that the listener accepted wins over a context that ended: Wait returns it. So a caller
that stops the wait learns if the browser already got there.
*/
func (l *Listener) Wait(ctx context.Context) (Answer, error) {
	select {
	case <-l.got:
	case <-l.done:
	case <-ctx.Done():
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.answer != nil {
		return *l.answer, nil
	}
	l.closeLocked()
	if err := ctx.Err(); err != nil {
		return Answer{}, err
	}
	if l.serveErr != nil {
		return Answer{}, fmt.Errorf("%w: %w", ErrClosed, l.serveErr)
	}
	return Answer{}, ErrClosed
}

// Finish tells the last page how the sign-in ended, and closes the listener. It returns when the
// browser has that page, or after a few seconds.
func (l *Listener) Finish(outcome Outcome) {
	l.mu.Lock()
	waiting := l.answer != nil && !l.closed && l.outcome == 0
	if waiting {
		l.outcome = outcome
		close(l.decided)
	}
	l.mu.Unlock()
	if waiting {
		t := time.NewTimer(l.limits.finish)
		defer t.Stop()
		select {
		case <-l.served:
		case <-l.done:
		case <-t.C:
		}
	}
	l.Close()
}

// Close ends the listener. It can run more than once, and each caller defers it.
func (l *Listener) Close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.closeLocked()
}

func (l *Listener) closeLocked() {
	if l.closed {
		return
	}
	l.closed = true
	close(l.done)
	_ = l.srv.Close()
	// The server closes the socket only after Serve started to use it.
	_ = l.ln.Close()
}

// handle gives every request that is not part of this sign-in an empty 404, and the wait goes on.
func (l *Listener) handle(w http.ResponseWriter, r *http.Request) {
	secure(w.Header())
	if r.Host == l.host {
		if r.Method == http.MethodGet && r.RequestURI == donePath && l.answered() {
			l.lastPage(w, r)
			return
		}
		if answer, ok := readAnswer(r, l.state); ok && l.accept(answer) {
			// The next address holds no code and no state.
			w.Header().Set("Location", donePath)
			w.WriteHeader(http.StatusSeeOther)
			return
		}
	}
	w.WriteHeader(http.StatusNotFound)
}

// accept keeps the first answer. The same answer again is accepted too, because a browser can send
// a request twice.
func (l *Listener) accept(answer Answer) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	switch {
	case l.closed:
		return false
	case l.answer != nil:
		return l.answer.equal(answer)
	}
	l.answer = &answer
	close(l.got)
	return true
}

func (l *Listener) answered() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.answer != nil && !l.closed
}

func (l *Listener) lastPage(w http.ResponseWriter, r *http.Request) {
	t := time.NewTimer(l.limits.page)
	defer t.Stop()
	select {
	case <-l.decided:
		writePage(w, "", l.outcome.page())
		l.serve.Do(func() { close(l.served) })
	case <-t.C:
		writeWaitingPage(w)
	case <-l.done:
	case <-r.Context().Done():
	}
}
