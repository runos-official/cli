// Package roidauth is the CLI side of sign-in through roid, the RunOS
// identity service: the device flow, the proof key that binds every token
// to this install, refresh rotation, logout, and the transport that proves
// possession of the key on each API call.
package roidauth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/runos-official/cli/internal/api"
	"github.com/runos-official/cli/internal/roidapi"
)

// ClientID is the OAuth client id roid registers for the CLI.
const ClientID = "runos-cli"

const deviceGrantType = "urn:ietf:params:oauth:grant-type:device_code"

// minPollInterval is the RFC 8628 floor between polls.
const minPollInterval = 5 * time.Second

// Error is an OAuth error answer from roid.
type Error struct {
	Status      int
	Code        string
	Description string
	// Reason names the case of a refusal, when roid sends one beside the code.
	Reason string
	// RetryAfter is the wait that the answer asks for in its Retry-After header.
	RetryAfter time.Duration
}

func (e *Error) Error() string {
	if e.Description != "" {
		return fmt.Sprintf("%s: %s", e.Code, e.Description)
	}
	return e.Code
}

// ErrNoVerdict marks a failed renewal that says nothing about the sign-in: the identity service was busy
// or not well, or something else answered in its place. The stored sign-in is as good as before.
var ErrNoVerdict = errors.New("the identity service gave no usable answer")

// noVerdict adds ErrNoVerdict to err and keeps its text.
type noVerdict struct{ error }

func (e noVerdict) Unwrap() []error { return []error{e.error, ErrNoVerdict} }

// isVerdict reports whether e is the identity service's own answer about the request. An answer with
// no code in it is not from the service: a proxy or the sign-in page of a network gave it.
func (e *Error) isVerdict() bool {
	return e.Status < http.StatusInternalServerError && e.Status != http.StatusTooManyRequests &&
		e.Code != noCode(e.Status)
}

// noCode is the code of an answer that names none.
func noCode(status int) string { return fmt.Sprintf("http_%d", status) }

// DeviceStart is roid's answer to a device authorization request.
type DeviceStart struct {
	DeviceCode              string `json:"device_code"`
	UserCode                string `json:"user_code"`
	VerificationURI         string `json:"verification_uri"`
	VerificationURIComplete string `json:"verification_uri_complete"`
	ExpiresIn               int    `json:"expires_in"`
	Interval                int    `json:"interval"`
}

// Tokens is a token answer: a short-lived access token and the refresh
// token that replaces itself on every use.
type Tokens struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int    `json:"expires_in"`
	CredentialID string `json:"credential_id"`
	Person       Person `json:"person"`
}

// Identity is who the session signs in as.
type Identity struct {
	PersonID  string   `json:"person_id"`
	Method    string   `json:"method"`
	Assurance int      `json:"assurance"`
	Accounts  []string `json:"accounts"`

	// Name and Email are of the token answer, and AccountLabels names the accounts by their id. Each
	// is for display and can be empty.
	Name          string            `json:"-"`
	Email         string            `json:"-"`
	AccountLabels map[string]string `json:"-"`
}

// Client calls roid's CLI endpoints through internal/api.
type Client struct {
	api     *api.Client
	issuer  string // the issuer URL; proofs name it with each path
	apiBase string
	// router reaches /v1/me and /user/accounts, which are rapi routes: on prod the API host serves them and
	// the issuer answers 404; on dev the API host is conductor, which answers 404 for /v1/me, and the
	// issuer serves both. It tries the API host and, after a 404, the issuer (roidapi.Router).
	router *roidapi.Router
	Now    func() time.Time
	// Sleep replaces the wait between two requests, for a test. Nil means a wait that the context ends.
	Sleep func(time.Duration)
}

// NewClient returns a client for the roid issuer at issuerURL.
func NewClient(issuerURL string) *Client {
	return NewClientWithAPI(issuerURL, issuerURL)
}

// NewClientWithAPI is NewClient for a deployment whose identity routes (/v1/me, /user/accounts) are
// reached on apiURL first and, when that answers 404, on the issuer at issuerURL, which serves the OIDC
// routes. The device poll and the refresh always go to the issuer.
func NewClientWithAPI(issuerURL, apiURL string) *Client {
	iss := strings.TrimRight(issuerURL, "/")
	apiBase := strings.TrimRight(apiURL, "/")
	if apiBase == "" {
		apiBase = iss
	}
	return &Client{api: api.NewClient(iss), issuer: iss, apiBase: apiBase, router: roidapi.NewRouter(apiBase, iss), Now: time.Now}
}

// proof is the ProofHeader for one request to roid: method and path on
// the issuer (FPL321 c5).
func (c *Client) proof(key *Key, purpose, subject, method, path string) (http.Header, error) {
	return c.proofAt(c.issuer, key, purpose, subject, method, path)
}

// proofAt is proof for a request to the host at origin.
func (c *Client) proofAt(origin string, key *Key, purpose, subject, method, path string) (http.Header, error) {
	h, err := key.header(purpose, subject, method, origin+path, c.Now())
	if err != nil {
		return nil, err
	}
	return proofOnly(h), nil
}

// call sends one request and turns a non-2xx answer into an *Error.
func (c *Client) call(r api.Request, out any) error {
	return c.callOn(c.api, r, out)
}

// callOn is call on the given host's client.
func (c *Client) callOn(host *api.Client, r api.Request, out any) error {
	res, err := host.Send(r)
	return c.finish(res, err, out)
}

// finish turns one exchange into the decoded answer or an *Error.
func (c *Client) finish(res *api.Result, err error, out any) error {
	if err != nil {
		return fmt.Errorf("could not reach the RunOS identity service: %w", err)
	}
	if !res.OK() {
		e := &Error{Status: res.StatusCode, RetryAfter: retryAfter(res.Header)}
		var envelope struct {
			Error       json.RawMessage `json:"error"`
			Description string          `json:"error_description"`
			Code        string          `json:"code"`
			Reason      string          `json:"reason"`
		}
		if res.Decode(&envelope) == nil {
			e.Code, e.Description, e.Reason = errorCode(envelope.Error), envelope.Description, envelope.Reason
			if e.Code == "" {
				e.Code = envelope.Code
			}
		}
		if e.Code == "" {
			e.Code = noCode(res.StatusCode)
		}
		return e
	}
	if out == nil {
		return nil
	}
	if err := res.Decode(out); err != nil {
		return noVerdict{err}
	}
	return nil
}

// retryAfter reads a Retry-After header that counts seconds, the form roid sends.
func retryAfter(h http.Header) time.Duration {
	seconds, err := strconv.Atoi(h.Get("Retry-After"))
	if err != nil || seconds < 0 {
		return 0
	}
	return time.Duration(seconds) * time.Second
}

// errorCode reads the code of an error answer: the OAuth form names it in "error", every other route of
// the service in "error.code".
func errorCode(raw json.RawMessage) string {
	var code string
	if json.Unmarshal(raw, &code) == nil {
		return code
	}
	var body struct {
		Code string `json:"code"`
	}
	if json.Unmarshal(raw, &body) == nil {
		return body.Code
	}
	return ""
}

func proofOnly(v string) http.Header { return http.Header{ProofHeader: {v}} }

// StartDevice opens a device authorization bound to key.
func (c *Client) StartDevice(key *Key) (DeviceStart, error) {
	var d DeviceStart
	err := c.call(api.Request{Method: http.MethodPost, Path: "/device/authorize",
		Form: url.Values{"client_id": {ClientID}, "dpop_jkt": {key.Thumbprint()}}}, &d)
	return d, err
}

// PollDevice polls until the person approves, the code expires, or roid
// refuses. onPending runs after each authorization_pending answer. An error
// for an answer that the CLI cannot read comes with the tokens that the
// answer did hold: the caller revokes them.
func (c *Client) PollDevice(ctx context.Context, d DeviceStart, key *Key, onPending func()) (Tokens, error) {
	interval := time.Duration(d.Interval) * time.Second
	if interval < minPollInterval {
		interval = minPollInterval
	}
	deadline := c.Now().Add(time.Duration(d.ExpiresIn) * time.Second)
	for c.Now().Before(deadline) {
		if err := ctx.Err(); err != nil {
			return Tokens{}, err
		}
		if err := c.pause(ctx, interval); err != nil {
			return Tokens{}, err
		}
		if err := ctx.Err(); err != nil {
			return Tokens{}, err
		}
		var t Tokens
		hdr, err := c.proof(key, purposeDevicePoll, subjectHash(d.DeviceCode), http.MethodPost, "/device/token")
		if err != nil {
			return Tokens{}, err
		}
		// The issuer may already have issued a credential. Keep the response
		// under the HTTP client timeout so a cancelled sign-in can revoke it.
		res, sendErr := c.api.SendContext(context.WithoutCancel(ctx), api.Request{Method: http.MethodPost, Path: "/device/token",
			Form:   url.Values{"grant_type": {deviceGrantType}, "device_code": {d.DeviceCode}, "client_id": {ClientID}},
			Header: hdr})
		err = c.finish(res, sendErr, &t)
		if err == nil {
			return t, nil
		}
		var oe *Error
		if !errors.As(err, &oe) {
			return t, err
		}
		switch oe.Code {
		case "authorization_pending":
			if onPending != nil {
				onPending()
			}
		case "slow_down":
			interval += minPollInterval
		default:
			return Tokens{}, err
		}
	}
	return Tokens{}, &Error{Code: "expired_token", Description: "the sign-in code expired before it was approved"}
}

// pause waits d. It returns the error of ctx as soon as ctx ends.
func (c *Client) pause(ctx context.Context, d time.Duration) error {
	if c.Sleep != nil {
		c.Sleep(d)
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// Refresh spends a refresh token and returns its replacement. An error that is no verdict on the
// refresh token is ErrNoVerdict, or a transport error.
func (c *Client) Refresh(refresh string, key *Key) (Tokens, error) {
	var t Tokens
	hdr, err := c.proof(key, purposeRefresh, subjectHash(refresh), http.MethodPost, "/cli/token")
	if err != nil {
		return Tokens{}, err
	}
	err = c.call(api.Request{Method: http.MethodPost, Path: "/cli/token",
		JSON:   map[string]string{"grant_type": "refresh_token", "refresh_token": refresh},
		Header: hdr}, &t)
	var oe *Error
	switch {
	case errors.As(err, &oe) && !oe.isVerdict():
		return Tokens{}, noVerdict{err}
	case err != nil:
		return Tokens{}, err
	case t.AccessToken == "" || t.RefreshToken == "":
		return Tokens{}, noVerdict{errors.New("the answer of the identity service holds no token")}
	}
	return t, nil
}

// Logout revokes the whole token family the refresh token belongs to.
func (c *Client) Logout(refresh string) error {
	return c.logoutContext(context.Background(), refresh)
}

func (c *Client) logoutContext(ctx context.Context, refresh string) error {
	res, err := c.api.SendContext(ctx, api.Request{Method: http.MethodPost, Path: "/cli/logout", JSON: map[string]string{"token": refresh}})
	return c.finish(res, err, nil)
}

// identity reads who the access token signs in as, and their accounts. Both reads are rapi routes and go
// through the router. This runs before the token is registered with the proof transport, so each request
// carries an explicit proof, built for the origin it goes to: the retry on the issuer gets its own.
func (c *Client) identity(ctx context.Context, access string, key *Key) (Identity, error) {
	get := func(path string, out any) error {
		proofFor := func(origin string) (http.Header, error) {
			return c.proofAt(origin, key, purposeAccess, subjectHash(access), http.MethodGet, path)
		}
		res, err := c.router.SendForContext(ctx, api.Request{Method: http.MethodGet, Path: path, Token: access}, proofFor)
		return c.finish(res, err, out)
	}
	var id Identity
	if err := get("/v1/me", &id); err != nil {
		return Identity{}, err
	}
	// conductor's GET /user/accounts lists objects (aid, name, role); the session keeps the ids, and
	// the labels for display.
	var accts struct {
		Accounts []json.RawMessage `json:"accounts"`
	}
	if err := get("/user/accounts", &accts); err != nil {
		return Identity{}, err
	}
	id.AccountLabels = map[string]string{}
	for _, raw := range accts.Accounts {
		aid := accountID(raw)
		if aid == "" {
			continue
		}
		id.Accounts = append(id.Accounts, aid)
		// A bare id has no label, and a field of another type does not take the others with it.
		var row api.UserAccount
		_ = json.Unmarshal(raw, &row)
		if label := row.Label(); label != "" {
			id.AccountLabels[aid] = label
		}
	}
	return id, nil
}

// accountID reads one entry of a /user/accounts answer. conductor lists
// objects with an aid; roid's own copy of the route, which a deployment
// without a front service serves on the issuer host, lists bare ids.
func accountID(raw json.RawMessage) string {
	var bare string
	if json.Unmarshal(raw, &bare) == nil {
		return bare
	}
	var obj struct {
		AID string `json:"aid"`
	}
	if json.Unmarshal(raw, &obj) == nil {
		return obj.AID
	}
	return ""
}
