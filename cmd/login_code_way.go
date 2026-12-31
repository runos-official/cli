package cmd

import (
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
		return d.VerificationURI, nil
	}
	if d.VerificationURIComplete != "" {
		return d.VerificationURIComplete, nil
	}
	return d.VerificationURI, nil
}

/*
showCodeRequest shows a code request to the person and opens the approval page. An error stops the
sign-in before the first poll.

The approval page is the Console of the issuer's environment. An address on another origin means
that the profile mixes environments, so no code is shown and no browser opens.
*/
func showCodeRequest(cfg *config.Config, report signInReporter, d roidauth.DeviceStart, plain, autoOpenBrowser bool) error {
	if mm := config.CheckApprovalOrigin(cfg.AuthIssuer, cfg.GetConsoleURL(), d.VerificationURI, d.VerificationURIComplete); mm != nil {
		return mm
	}
	address, err := approvalAddress(d, plain)
	if err != nil {
		return err
	}
	report.DeviceCode(d.UserCode, address)
	if !autoOpenBrowser {
		report.BrowserOpened(false, address)
		return nil
	}
	time.Sleep(browserOpenDelay)
	report.BrowserOpened(openBrowser(address) == nil, address)
	return nil
}
