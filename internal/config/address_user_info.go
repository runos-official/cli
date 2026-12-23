package config

import (
	"net/url"
	"strings"
)

// WithoutUserInfo is an address without its user name and password. The CLI never needs them: its
// requests carry their own credential. An error of net/http prints the user name of the address it
// could not reach, and a user name can be a token, so the address in force must not have one
// (FCR 3288). An address that does not parse returns as it is; CheckAPIURLTransport refuses it.
func WithoutUserInfo(address string) string {
	u, err := url.Parse(address)
	if err != nil || u.User == nil {
		return address
	}
	start := strings.Index(address, "//") + len("//")
	end := len(address)
	if i := strings.IndexAny(address[start:], "/?#"); i >= 0 {
		end = start + i
	}
	return address[:start] + address[start+strings.LastIndex(address[start:end], "@")+1:]
}

// PrintedAddress is an address as an output that names it whole shows it: without its user name and
// password. When an "@" is left, the parts cannot be told apart and the address is not shown.
func PrintedAddress(address string) string {
	if shown := WithoutUserInfo(address); !strings.Contains(shown, "@") {
		return shown
	}
	return hiddenAddress
}
