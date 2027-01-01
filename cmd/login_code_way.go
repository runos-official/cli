package cmd

import (
	"context"
	"errors"
	"time"

	"github.com/runos-official/cli/internal/config"
	"github.com/runos-official/cli/internal/roidauth"

	"github.com/spf13/cobra"
)

// registerNoBrowserFlag puts --no-browser, with one help text, on the commands that sign in.
func registerNoBrowserFlag(commands ...*cobra.Command) {
	for _, command := range commands {
		command.Flags().Bool("no-browser", false, "Do not open a browser. Print the address and the code, so that you can open the address on any computer")
	}
}

/*
approvalAddress picks the address that the person gets for a code request.

plain is set when the sign-in service announces the new ways. The person then gets the address that
holds no code, and never the complete link, so an answer without the plain address is an error.
Without the signal the person gets the complete link, as CLI 1.28.1 gives it.
*/
func approvalAddress(d roidauth.DeviceStart, plain bool) (string, error) {
	if plain {
		if d.VerificationURI == "" {
			return "", errors.New("the sign-in service sent no address for the approval page")
		}
		if !d.HasPlainAddress() {
			return "", errors.New("the sign-in service sent an approval address with a query or fragment")
		}
		return d.VerificationURI, nil
	}
	if d.VerificationURIComplete != "" {
		return d.VerificationURIComplete, nil
	}
	return d.VerificationURI, nil
}

/*
byCode shows a code request to the person and opens the approval page. An error stops the
sign-in before the first poll.

The approval page is the Console of the issuer's environment. An address on another origin means
that the profile mixes environments, so no code is shown and no browser opens.
*/
func (f *loginFlow) byCode(ctx context.Context, key *roidauth.Key, start *roidauth.DeviceStart) (roidauth.Tokens, error) {
	f.way = wayCode
	var watch *browserWatch
	defer func() { watch.stop() }()
	f.session.OnPending = func() {
		if watch != nil {
			watch.mu.Lock()
			defer watch.mu.Unlock()
		}
		f.report.Pending()
	}
	return f.session.ObtainByCode(ctx, key, start, func(d roidauth.DeviceStart) error {
		cfg, report, plain := f.cfg, f.report, f.signal
		if mm := config.CheckApprovalOrigin(cfg.AuthIssuer, cfg.GetConsoleURL(), d.VerificationURI, d.VerificationURIComplete); mm != nil {
			return mm
		}
		address, err := approvalAddress(d, plain)
		if err != nil {
			return err
		}
		report.DeviceCode(d.UserCode, address)
		if !f.open {
			report.BrowserOpened(false, wayCode)
			return nil
		}
		timer := time.NewTimer(browserOpenDelay)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
		}
		watch = watchBrowser(report, address, wayCode)
		return nil
	})
}
