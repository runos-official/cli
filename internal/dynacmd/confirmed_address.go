package dynacmd

import (
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/runos-official/cli/internal/output"
)

// hiddenAddress stands for an API address that a report cannot show without a risk.
const hiddenAddress = "(an address that is not shown)"

// shownAddress is an API address as a report names it: the scheme and the host only. A saved
// address can hold a credential as user information, in its path, in its query or in its
// fragment, and a report goes to terminals, CI logs and MCP clients. An address whose parts
// cannot be told apart for certain is not shown at all.
func shownAddress(address string) string {
	if address == "" {
		return "not set"
	}
	u, err := url.Parse(address)
	// An "@" after the host means that a password with a "/", "?" or "#" cut the address in
	// the wrong place, so a part of it can read as the host.
	if err != nil || u.Scheme == "" || u.Host == "" || strings.Contains(u.Path+u.RawQuery+u.Fragment, "@") {
		return hiddenAddress
	}
	return output.Printable((&url.URL{Scheme: u.Scheme, Host: u.Host}).String())
}

// withoutRequestAddress drops the address from the error of a request that got no answer.
// net/http masks the password of an address there, and prints its user name, which can be a
// token. Every other error returns as it is.
func withoutRequestAddress(err error) error {
	var request *url.Error
	if !errors.As(err, &request) {
		return err
	}
	return fmt.Errorf("request failed: %w", request.Err)
}
