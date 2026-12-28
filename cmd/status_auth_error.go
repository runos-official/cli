package cmd

import (
	"errors"
	"net"
	"net/url"

	"github.com/runos-official/cli/internal/auth"
)

/*
Why a failed token request has a KIND (FCR160).

Two things end one and they are not the same fact:

  - The credential was never judged: a timeout, a dead link, DNS. This says nothing at all about the
    sign-in, and the remedy is the network. It is usually over by the next poll.
  - The sign-in is genuinely gone, and the remedy is the browser.

Reporting both as "not signed in" is how a ten second wifi blip became a menu-bar banner that named
neither the problem nor anything to do about it.

A client branches on the kind. Never on the sentence: a message is written for a person and is
expected to be reworded, so a caller matching on it breaks silently the first time it improves.
*/
const (
	authErrorNetwork  = "network"
	authErrorRejected = "rejected"
)

// applyAuthError puts a failed token request into the status: the kind, the sentence for a person,
// and for a network failure also the detail.
func applyAuthError(status map[string]any, err error) {
	if isNetworkFailure(err) {
		status["authErrorKind"] = authErrorNetwork
		status["authError"] = "Could not reach the sign-in service. Check your connection; your sign-in is unaffected."
		status["authErrorDetail"] = err.Error()
		return
	}
	status["authError"] = err.Error()
	if errors.Is(err, auth.ErrNotAuthenticated) {
		status["authErrorKind"] = authErrorRejected
	}
}

// isNetworkFailure reports whether err is a request that got no answer. Every transport failure from
// net/http arrives wrapped in one of these two, and matching on the TYPE rather than on the text is
// what keeps this working when Go rewords a timeout.
func isNetworkFailure(err error) bool {
	var urlErr *url.Error
	var netErr *net.OpError
	return !errors.Is(err, auth.ErrNotAuthenticated) && (errors.As(err, &urlErr) || errors.As(err, &netErr))
}
