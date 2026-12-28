// Package api provides the HTTP client for the Conductor API.
package api

import (
	"net/http"
	"strings"
	"time"
)

// Client is an HTTP client for communicating with the Conductor API.
type Client struct {
	baseURL    string
	httpClient *http.Client
}

// NewClient creates a new API client configured with the given base URL.
func NewClient(baseURL string) *Client {
	return NewClientWithTimeout(baseURL, 10*time.Second)
}

// NewClientWithTimeout creates a client whose calls carry the given
// deadline. Used by a probe made only to EXPLAIN a failure the user
// already has, which must give up quickly rather than add its own wait
// to a command that has already failed.
func NewClientWithTimeout(baseURL string, timeout time.Duration) *Client {
	return &Client{
		baseURL: baseURL,
		httpClient: &http.Client{
			Timeout:   timeout,
			Transport: NewTransport(),
		},
	}
}

// BaseURL returns the client's base URL, for the few callers that must build a request the
// generic Do helper cannot express (a conditional GET carrying If-None-Match). Prefer Do.
func (c *Client) BaseURL() string {
	return strings.TrimRight(c.baseURL, "/")
}

// HTTP exposes the underlying client so a caller building its own *http.Request (again, only for
// headers Do does not set) shares this client's timeout and transport.
func (c *Client) HTTP() *http.Client {
	return c.httpClient
}
