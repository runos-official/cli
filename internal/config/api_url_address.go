package config

import (
	"net/url"
	"strings"
)

// hiddenAddress stands for an API address that a text cannot show without a risk.
const hiddenAddress = "(an address that is not shown)"

// ShownAddress is an API address as a report names it: the scheme and the host only. An address
// can hold a credential as user information, in its path, in its query or in its fragment, and a
// report goes to terminals, CI logs and MCP clients. An address whose parts cannot be told apart
// for certain is not shown at all.
func ShownAddress(address string) string {
	u, err := url.Parse(address)
	// An "@" after the host means that a password with a "/", "?" or "#" cut the address in
	// the wrong place, so a part of it can read as the host.
	if err != nil || u.Scheme == "" || u.Host == "" || strings.Contains(u.Path+u.RawQuery+u.Fragment, "@") {
		return hiddenAddress
	}
	return (&url.URL{Scheme: u.Scheme, Host: u.Host}).String()
}

// rejectedAddress is an address as its refusal quotes it: whole, so that the person sees the
// typing error, unless it has a part that can hold a credential. A path is such a part.
func rejectedAddress(address string) string {
	_, rest, found := strings.Cut(address, "://")
	if !found {
		rest = address
	}
	if strings.ContainsAny(address, `@?#\`) || strings.Contains(strings.TrimSuffix(rest, "/"), "/") {
		return ShownAddress(address)
	}
	return address
}
