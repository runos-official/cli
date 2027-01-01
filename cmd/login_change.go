package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/runos-official/cli/internal/localsignin"
	"github.com/runos-official/cli/internal/roidauth"
)

const offerCode = "Browser on another computer? Type c and press Enter to get a code."

func (f *loginFlow) changeInput() (*lineReader, io.Writer) {
	report, text := f.report.(textSignIn)
	if !text || !canAnswerSignIn(f.cmd) {
		return nil, nil
	}
	return terminalLines(), report.out
}

// waitForApproval lets the listener decide the race. Wait closes the port on
// cancellation unless it already accepted an answer. Join the input reader
// before the next question can take a line.
func waitForApproval(ctx context.Context, listener *localsignin.Listener, keyboard *lineReader, out io.Writer, watch *browserWatch) (localsignin.Answer, bool, error) {
	if keyboard == nil {
		answer, err := listener.Wait(ctx)
		return answer, false, err
	}
	wait, cancel := context.WithCancel(ctx)
	defer cancel()
	offer := func() {
		watch.mu.Lock()
		defer watch.mu.Unlock()
		fmt.Fprintln(out, "\n"+offerCode)
	}
	offer()
	choice := make(chan bool, 1)
	go func() {
		repeated := false
		for {
			line, err := keyboard.next(wait)
			if err != nil {
				choice <- false
				return
			}
			if strings.EqualFold(strings.TrimSpace(line), "c") {
				cancel()
				choice <- true
				return
			}
			if !repeated && wait.Err() == nil {
				offer()
				repeated = true
			}
		}
	}()
	answer, err := listener.Wait(wait)
	cancel()
	change := <-choice
	if change && (errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)) && ctx.Err() != context.Canceled {
		return localsignin.Answer{}, true, nil
	}
	return answer, false, err
}

// offerAfterWait keeps a c typed at the deadline. Both offers ask for the
// same change, so there is no discard between them.
func offerAfterWait(ctx context.Context, until time.Time, keyboard *lineReader, out io.Writer) bool {
	if keyboard == nil || ctx.Err() != nil || !time.Now().Before(until) {
		return false
	}
	wait, cancel := context.WithDeadline(ctx, until)
	defer cancel()
	fmt.Fprintln(out, "\nNobody approved the sign-in in time.")
	fmt.Fprintln(out, "Type c and press Enter to get a code, or press Enter to stop.")
	line, err := keyboard.next(wait)
	if err != nil || wait.Err() != nil {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "c", "y", "yes":
		return true
	}
	return false
}

func (f *loginFlow) changeToCode(ctx context.Context, key *roidauth.Key, request *roidauth.LocalRequest) (roidauth.Tokens, error) {
	if err := ctx.Err(); err != nil {
		return roidauth.Tokens{}, err
	}
	if !time.Now().Before(request.ChangeDeadline()) {
		return roidauth.Tokens{}, f.localError(errors.New("This sign-in can no longer change to a code"))
	}
	start, err := f.session.Client.ChangeToCode(ctx, key, request)
	switch {
	case errors.Is(err, roidauth.ErrLocalDenied):
		return roidauth.Tokens{}, &roidauth.Error{Code: "access_denied", Description: "The sign-in was denied in the browser"}
	case errors.Is(err, roidauth.ErrLocalEnded):
		err = errors.New("This sign-in can no longer change to a code")
	}
	if err != nil {
		return roidauth.Tokens{}, f.localError(err)
	}
	f.open = false
	return f.byCode(ctx, key, &start)
}
