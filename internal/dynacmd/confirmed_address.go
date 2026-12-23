package dynacmd

import (
	"errors"
	"fmt"
	"net/url"

	"github.com/runos-official/cli/internal/config"
	"github.com/runos-official/cli/internal/output"
)

// shownAddress is an API address as a report names it, on one printable line.
func shownAddress(address string) string {
	if address == "" {
		return "not set"
	}
	return output.Printable(config.ShownAddress(address))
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
