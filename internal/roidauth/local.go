package roidauth

// The local sign-in (FPL1083 C2, C5 and C6): the browser on this computer brings a code back to
// the CLI, and no person types anything. internal/localsignin holds the return address. The calls
// use the paths of the code sign-in.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/runos-official/cli/internal/api"
	"github.com/runos-official/cli/internal/localsignin"
)

const (
	localGrantType  = "authorization_code"
	changeGrantType = "urn:runos:params:oauth:grant-type:device_change"

	// A redemption stops this long after it started: the code lives 60 seconds.
	redeemWindow = 45 * time.Second
	retryEvery   = 2 * time.Second
)

var (
	// ErrLocalNotSupported means that this sign-in service, or what stands before it, refuses the
	// local way. The code way still works.
	ErrLocalNotSupported = errors.New("the sign-in service does not offer the sign-in through this computer")
	// ErrLocalDenied means that the person did not approve the local request.
	ErrLocalDenied = errors.New("the sign-in was not approved")
	// ErrLocalEnded means that the local request is dead, so a new request is safe.
	ErrLocalEnded = errors.New("the sign-in request ended")
)

// LocalRequest is an open sign-in that returns to this computer.
type LocalRequest struct {
	// ApprovalURI is the page on which the person approves. It holds a one-use reference.
	ApprovalURI string
	// ExpiresIn is the life of the request in seconds.
	ExpiresIn int

	deviceCode  localsignin.Secret
	attempt     localsignin.Attempt
	redirectURI string
	changeUntil time.Time // until then roid changes the request to a code
}

// ChangeDeadline returns the end of the change window measured from the start request.
func (r *LocalRequest) ChangeDeadline() time.Time { return r.changeUntil }

// LocalStart is the answer to a local start.
type LocalStart struct {
	// Local is nil when roid answered with an ordinary code request, which Code then holds. The
	// caller goes on with that request and starts no other.
	Local *LocalRequest
	Code  DeviceStart
}

// StartLocal opens a sign-in that returns to redirectURI, bound to key and to attempt.
func (c *Client) StartLocal(ctx context.Context, key *Key, redirectURI string, attempt localsignin.Attempt) (LocalStart, error) {
	var a struct {
		DeviceStart
		Request         string `json:"request"`
		ApprovalURI     string `json:"approval_uri"`
		ChangeExpiresIn int    `json:"change_expires_in"`
	}
	started := c.Now()
	res, err := c.api.SendContext(ctx, api.Request{Method: http.MethodPost, Path: "/device/authorize", Form: url.Values{
		"client_id": {ClientID}, "dpop_jkt": {key.Thumbprint()},
		"code_challenge": {attempt.Challenge}, "code_challenge_method": {"S256"},
		"redirect_uri": {redirectURI}, "state": {attempt.State.Reveal()},
	}})
	if err == nil && (res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden || res.StatusCode == http.StatusNotFound) {
		return LocalStart{}, fmt.Errorf("%w (HTTP %d)", ErrLocalNotSupported, res.StatusCode)
	}
	if err := c.finish(res, err, &a); err != nil {
		return LocalStart{}, withoutSecrets(err, attempt.State, attempt.Verifier)
	}
	unusable := errors.New("the identity service gave an answer to the start that the CLI cannot use")
	switch {
	case a.Request != "local":
		if !isCodeRequest(a.DeviceStart) {
			return LocalStart{}, unusable
		}
		return LocalStart{Code: a.DeviceStart}, nil
	case a.DeviceCode == "" || a.ExpiresIn <= 0 || a.ChangeExpiresIn <= 0 || !isApprovalAddress(a.ApprovalURI):
		return LocalStart{}, unusable
	}
	return LocalStart{Local: &LocalRequest{
		ApprovalURI: a.ApprovalURI, ExpiresIn: a.ExpiresIn,
		deviceCode: localsignin.NewSecret(a.DeviceCode), attempt: attempt, redirectURI: redirectURI,
		changeUntil: started.Add(time.Duration(a.ChangeExpiresIn) * time.Second),
	}}, nil
}

// isCodeRequest reports whether d holds what a code sign-in needs: the codes, the address and a life.
func isCodeRequest(d DeviceStart) bool {
	return d.DeviceCode != "" && d.UserCode != "" && d.HasPlainAddress() && d.ExpiresIn > 0
}

// HasPlainAddress checks the typed-code address, including empty query and fragment delimiters.
func (d DeviceStart) HasPlainAddress() bool {
	return d.VerificationURI != "" && !strings.ContainsAny(d.VerificationURI, "?#")
}

// isApprovalAddress reports whether s has the form of C2: the page /device with no query, and the
// reference in the fragment, which no server log and no Referer holds. The caller checks that the
// address is on the Console of the profile.
func isApprovalAddress(s string) bool {
	page, fragment, _ := strings.Cut(s, "#")
	reference, ok := strings.CutPrefix(fragment, "request=")
	if !ok || !localsignin.Base64URL(reference, 16, 128) || strings.Contains(page, "?") {
		return false
	}
	u, err := url.Parse(page)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != "" && u.User == nil && u.EscapedPath() == "/device"
}

/*
RedeemLocal trades the code that the browser brought back for the tokens. It needs the key and the
verifier of the start, so the code is of no use to anybody else.

An old replica, a busy service and a broken connection are tried again while the code lives. A
request on its way is not cut off when ctx ends, because roid can have issued the credential by
then. No error means that both tokens are there. An error for an answer that the CLI cannot use
comes with the tokens that the answer did hold: the caller revokes them.
*/
func (c *Client) RedeemLocal(ctx context.Context, key *Key, request *LocalRequest, code localsignin.Secret) (Tokens, error) {
	form := url.Values{
		"grant_type": {localGrantType}, "client_id": {ClientID}, "device_code": {request.deviceCode.Reveal()},
		"code": {code.Reveal()}, "code_verifier": {request.attempt.Verifier.Reveal()}, "redirect_uri": {request.redirectURI},
	}
	var t Tokens
	err := c.localStep(context.WithoutCancel(ctx), ctx, localStep{
		key: key, purpose: purposeDevicePoll, deviceCode: request.deviceCode, form: form,
		until: c.Now().Add(redeemWindow), firstWait: time.Second,
	}, &t)
	// The caller tells the browser how the redemption ended, so half an answer is no success.
	if err == nil && (t.AccessToken == "" || t.RefreshToken == "") {
		err = errors.New("the identity service gave an answer without both tokens. Run the command again")
	}
	return t, withoutSecrets(err, request.attempt.State, request.attempt.Verifier, code, request.deviceCode)
}

/*
ChangeToCode ends a local request and gives the code request that replaces it, for the same key.
The person can then sign in from any computer, and PollDevice takes the answer.

It never starts another request: while roid gives no verdict, the first request can still be
approved. ErrLocalEnded says that it is dead, and ErrLocalDenied that the person refused it. Any
other error says neither.
*/
func (c *Client) ChangeToCode(ctx context.Context, key *Key, request *LocalRequest) (DeviceStart, error) {
	var d DeviceStart
	err := c.localStep(ctx, ctx, localStep{
		key: key, purpose: purposeDeviceChange, deviceCode: request.deviceCode,
		form: url.Values{"grant_type": {changeGrantType}, "client_id": {ClientID}, "device_code": {request.deviceCode.Reveal()}},
		// A change that meets the cap of pending requests can be tried again. A set of replicas
		// with different builds sends that refusal as a 400.
		alsoRetry: "temporarily_unavailable",
		until:     request.changeUntil, firstWait: retryEvery,
	}, &d)
	err = withoutSecrets(err, request.attempt.State, request.attempt.Verifier, request.deviceCode)
	var oe *Error
	switch {
	case errors.As(err, &oe) && oe.Code == "access_denied":
		return DeviceStart{}, fmt.Errorf("%w: %w", ErrLocalDenied, err)
	// roid answers "unknown" to a proof that it refuses, too. The request is then alive.
	case errors.As(err, &oe) && oe.Code == "invalid_grant" && oe.Reason != "unknown":
		return DeviceStart{}, fmt.Errorf("%w: %w", ErrLocalEnded, err)
	case err != nil:
		return DeviceStart{}, err
	case !isCodeRequest(d):
		return DeviceStart{}, errors.New("the identity service gave an answer to the change that the CLI cannot use")
	}
	return d, nil
}

// localStep is a request on the token path for a local sign-in, and how long it is tried again.
type localStep struct {
	key        *Key
	purpose    string
	deviceCode localsignin.Secret
	form       url.Values
	alsoRetry  string // an error code that is tried again, beside those of every step
	until      time.Time
	firstWait  time.Duration
}

// localStep sends s until it gets a verdict, until s.until or until wait ends. send is the context
// of each request.
func (c *Client) localStep(send, wait context.Context, s localStep, out any) error {
	pause := s.firstWait
	for {
		if err := wait.Err(); err != nil {
			return err
		}
		// A new proof each time: roid takes each proof once.
		header, err := c.proof(s.key, s.purpose, subjectHash(s.deviceCode.Reveal()), http.MethodPost, "/device/token")
		if err != nil {
			return err
		}
		res, sendErr := c.api.SendContext(send, api.Request{Method: http.MethodPost, Path: "/device/token", Form: s.form, Header: header})
		err = c.finish(res, sendErr, out)
		if err == nil {
			return nil
		}
		var oe *Error
		var tooOld *api.UpdateRequiredError
		switch {
		case errors.As(err, &oe):
			if oe.Code != "unsupported_grant_type" && oe.Code != s.alsoRetry &&
				oe.Status != http.StatusTooManyRequests && oe.Status < http.StatusInternalServerError {
				return err
			}
			pause = max(pause, oe.RetryAfter)
		// Without a transport error, the answer came and the CLI cannot read it.
		case sendErr == nil || errors.As(err, &tooOld):
			return err
		}
		if c.Now().Add(pause).After(s.until) {
			return err
		}
		if stopped := c.pause(wait, pause); stopped != nil {
			return stopped
		}
		pause = retryEvery
	}
}

// withoutSecrets takes each secret of the sign-in out of the text of err. roid writes the text of a
// refusal, and the CLI cannot know what it repeats.
func withoutSecrets(err error, secrets ...localsignin.Secret) error {
	if err == nil {
		return nil
	}
	pairs := make([]string, 0, 2*len(secrets))
	for _, s := range secrets {
		if text := s.Reveal(); text != "" {
			pairs = append(pairs, text, s.String())
		}
	}
	hide := strings.NewReplacer(pairs...).Replace
	var oe *Error
	if errors.As(err, &oe) {
		clean := *oe
		clean.Code, clean.Description, clean.Reason = hide(oe.Code), hide(oe.Description), hide(oe.Reason)
		return &clean
	}
	if text := err.Error(); hide(text) != text {
		return errors.New(hide(text))
	}
	return err
}
