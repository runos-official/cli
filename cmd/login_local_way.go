package cmd

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/runos-official/cli/internal/config"
	"github.com/runos-official/cli/internal/localsignin"
	"github.com/runos-official/cli/internal/roidauth"
	"github.com/spf13/cobra"
)

var listenForLogin = localsignin.Listen

type loginFlow struct {
	cmd          *cobra.Command
	account      string
	cfg          *config.Config
	report       signInReporter
	session      *roidauth.Session
	signal, open bool
	way          signInWay
}

func (f *loginFlow) obtain(ctx context.Context, key *roidauth.Key) (roidauth.Tokens, error) {
	if f.way == wayCode {
		return f.byCode(ctx, key, nil)
	}
	attempt := localsignin.NewAttempt()
	listener, err := listenForLogin(attempt.State)
	if err != nil {
		return f.byCode(ctx, key, nil)
	}
	defer listener.Close()
	start, err := f.session.Client.StartLocal(ctx, key, listener.RedirectURI(), attempt)
	if errors.Is(err, roidauth.ErrLocalNotSupported) {
		listener.Close()
		return f.byCode(ctx, key, nil)
	}
	if err != nil {
		return roidauth.Tokens{}, f.localError(err)
	}
	if start.Local == nil {
		listener.Close()
		return f.byCode(ctx, key, &start.Code)
	}
	request := start.Local
	deadline := time.Now().Add(time.Duration(request.ExpiresIn)*time.Second + 10*time.Second)
	if mm := config.CheckLocalApprovalOrigin(f.cfg.AuthIssuer, f.cfg.GetConsoleURL(), request.ApprovalURI); mm != nil {
		return roidauth.Tokens{}, mm
	}
	if err := ctx.Err(); err != nil {
		return roidauth.Tokens{}, err
	}
	f.report.BrowserSignIn(request.ApprovalURI)
	watch := watchBrowser(f.report, request.ApprovalURI, wayLocal)
	wait, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	keyboard, out := f.changeInput()
	answer, change, err := waitForApproval(wait, listener, keyboard, out, watch)
	watch.stop()
	if ctx.Err() != nil {
		return roidauth.Tokens{}, ctx.Err()
	}
	if errors.Is(err, context.DeadlineExceeded) {
		change = offerAfterWait(ctx, request.ChangeDeadline(), keyboard, out)
		if ctx.Err() != nil {
			return roidauth.Tokens{}, ctx.Err()
		}
		err = &roidauth.Error{Code: "expired_token", Description: "Nobody approved the sign-in in time"}
	}
	if change {
		return f.changeToCode(ctx, key, request)
	}
	if err != nil {
		return roidauth.Tokens{}, f.localError(err)
	}
	if answer.Denied {
		listener.Finish(localsignin.Denied)
		return roidauth.Tokens{}, &roidauth.Error{Code: "access_denied", Description: "You did not approve the sign-in"}
	}
	tokens, err := f.session.Client.RedeemLocal(ctx, key, request, answer.Code)
	if err != nil {
		listener.Finish(localsignin.Failed)
		return tokens, f.localError(err)
	}
	listener.Finish(localsignin.Redeemed)
	return tokens, nil
}

func (f *loginFlow) localError(err error) error {
	if errors.Is(err, context.Canceled) {
		return err
	}
	command := f.cmd.CommandPath()
	if f.account != "" {
		command += " " + f.account
	}
	return fmt.Errorf("%w. If your browser is on another computer, run '%s --no-browser'", err, command)
}
