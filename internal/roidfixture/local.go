package roidfixture

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
)

const (
	redeemGrant = "authorization_code"
	changeGrant = "urn:runos:params:oauth:grant-type:device_change"
)

// returnAddress is the one form of return address that a local request takes (FPL1083 C7).
var returnAddress = regexp.MustCompile(`^http://127\.0\.0\.1:([1-9][0-9]{0,4})/runos-cli/callback$`)

var (
	digest     = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)
	stateShape = regexp.MustCompile(`^[A-Za-z0-9_-]{32,128}$`)
)

type localState string

const (
	pending  localState = "pending"
	approved localState = "approved"
	denied   localState = "denied"
	redeemed localState = "redeemed"
	changed  localState = "changed_to_code"
)

type localRequest struct {
	state                                                            localState
	reference, thumbprint, challenge, redirectURI, clientState, code string
}

/*
Local is the local sign-in part of a fake identity service: the start, the decision of the person,
the redemption and the change to a code (FPL1083 C2 to C7). The host fake serves everything else,
the code sign-in too.
*/
type Local struct {
	// Origin is the origin that a proof on r must name.
	Origin func(r *http.Request) string
	// Console is the origin of the approval page.
	Console string
	Proofs  *Proofs
	// Issue gives the token answer of a redemption.
	Issue func(thumbprint string) any
	// CodeRequest starts the code request that a change makes, and gives its answer.
	CodeRequest func(thumbprint string) any

	mu       sync.Mutex
	requests map[string]*localRequest // by device code
	old      int
	starts   int
	secrets  []string
}

// Wrap serves the local steps and gives every other request to next.
func (l *Local) Wrap(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		switch {
		case r.URL.Path == "/device/authorize" && r.PostForm.Has("redirect_uri"):
			// An old replica ignores the new fields and starts a code request.
			if !l.actAsOld() {
				l.start(w, r)
				return
			}
		case r.URL.Path == "/device/token" && r.PostForm.Get("grant_type") == redeemGrant:
			l.unlessOld(w, r, l.redeem)
			return
		case r.URL.Path == "/device/token" && r.PostForm.Get("grant_type") == changeGrant:
			l.unlessOld(w, r, l.change)
			return
		}
		next(w, r)
	}
}

// ActAsOldReplica makes the next requests of the local way reach a replica that does not know it.
func (l *Local) ActAsOldReplica(requests int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.old = requests
}

func (l *Local) actAsOld() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.old == 0 {
		return false
	}
	l.old--
	return true
}

// unlessOld refuses a grant type as an old replica does, and spends nothing.
func (l *Local) unlessOld(w http.ResponseWriter, r *http.Request, next http.HandlerFunc) {
	if l.actAsOld() {
		refuse(w, http.StatusBadRequest, "unsupported_grant_type", "")
		return
	}
	next(w, r)
}

// Starts counts the local requests that were started.
func (l *Local) Starts() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.starts
}

// Secrets gives each state, returned code and verifier that the service saw or made. No output of
// the CLI may hold one.
func (l *Local) Secrets() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.secrets)
}

// Approve is the click of the person on the approval page. It gives the address that the browser
// goes to.
func (l *Local) Approve(approvalURI string) (string, error) {
	return l.decide(approvalURI, approved)
}

// Deny is the refusal of the person on the approval page.
func (l *Local) Deny(approvalURI string) (string, error) { return l.decide(approvalURI, denied) }

func (l *Local) decide(approvalURI string, to localState) (string, error) {
	_, reference, ok := strings.Cut(approvalURI, "#request=")
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, q := range l.requests {
		if !ok || q.reference != reference || q.state != pending {
			continue
		}
		answer := url.Values{"state": {q.clientState}}
		q.state = to
		if to == approved {
			q.code = randomText(32)
			l.secrets = append(l.secrets, q.code)
			answer.Set("code", q.code)
		} else {
			answer.Set("error", "access_denied")
		}
		return q.redirectURI + "?" + answer.Encode(), nil
	}
	return "", errors.New("roidfixture: no pending request has this reference")
}

func (l *Local) start(w http.ResponseWriter, r *http.Request) {
	f := r.PostForm
	if f.Get("client_id") != "runos-cli" || !digest.MatchString(f.Get("dpop_jkt")) || f.Get("scope") != "" ||
		!digest.MatchString(f.Get("code_challenge")) || f.Get("code_challenge_method") != "S256" ||
		!stateShape.MatchString(f.Get("state")) || !returnAddress.MatchString(f.Get("redirect_uri")) ||
		r.Header.Get("Authorization") != "" {
		refuse(w, http.StatusBadRequest, "invalid_request", "")
		return
	}
	deviceCode, reference := randomText(32), randomText(48)
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.requests == nil {
		l.requests = map[string]*localRequest{}
	}
	l.requests[deviceCode] = &localRequest{state: pending, reference: reference, thumbprint: f.Get("dpop_jkt"),
		challenge: f.Get("code_challenge"), redirectURI: f.Get("redirect_uri"), clientState: f.Get("state")}
	l.starts++
	l.secrets = append(l.secrets, f.Get("state"))
	answer(w, map[string]any{"request": "local", "device_code": deviceCode,
		"approval_uri": l.Console + "/device#request=" + reference, "expires_in": 300, "change_expires_in": 900})
}

// proven finds the request of the device code of r and checks the proof for purpose.
func (l *Local) proven(r *http.Request, purpose string) (*localRequest, bool) {
	deviceCode := r.PostForm.Get("device_code")
	sum := sha256.Sum256([]byte(deviceCode))
	l.mu.Lock()
	q, ok := l.requests[deviceCode]
	l.mu.Unlock()
	if !ok || r.PostForm.Get("client_id") != "runos-cli" ||
		!l.Proofs.Check(r, l.Origin(r), purpose, hex.EncodeToString(sum[:]), q.thumbprint) {
		return nil, false
	}
	return q, true
}

// spent refuses a step on a request whose state allows it no more.
func spent(w http.ResponseWriter, state localState) {
	switch state {
	case denied:
		refuse(w, http.StatusBadRequest, "access_denied", "denied")
	default:
		refuse(w, http.StatusBadRequest, "invalid_grant", string(state))
	}
}

func (l *Local) redeem(w http.ResponseWriter, r *http.Request) {
	q, ok := l.proven(r, "device-poll")
	if !ok {
		refuse(w, http.StatusBadRequest, "invalid_grant", "unknown")
		return
	}
	f := r.PostForm
	sum := sha256.Sum256([]byte(f.Get("code_verifier")))
	l.mu.Lock()
	l.secrets = append(l.secrets, f.Get("code_verifier"))
	switch {
	case q.state != approved:
		state := q.state
		l.mu.Unlock()
		spent(w, state)
		return
	case f.Get("code") != q.code || base64.RawURLEncoding.EncodeToString(sum[:]) != q.challenge ||
		f.Get("redirect_uri") != q.redirectURI:
		l.mu.Unlock()
		refuse(w, http.StatusBadRequest, "invalid_grant", "mismatch")
		return
	}
	q.state = redeemed
	l.mu.Unlock()
	answer(w, l.Issue(q.thumbprint))
}

func (l *Local) change(w http.ResponseWriter, r *http.Request) {
	q, ok := l.proven(r, "device-change")
	if !ok {
		refuse(w, http.StatusBadRequest, "invalid_grant", "unknown")
		return
	}
	l.mu.Lock()
	if q.state != pending && q.state != approved {
		state := q.state
		l.mu.Unlock()
		spent(w, state)
		return
	}
	q.state = changed
	l.mu.Unlock()
	answer(w, l.CodeRequest(q.thumbprint))
}

func randomText(bytes int) string {
	b := make([]byte, bytes)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func answer(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func refuse(w http.ResponseWriter, status int, code, reason string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	body := map[string]string{"error": code}
	if reason != "" {
		body["reason"] = reason
	}
	_ = json.NewEncoder(w).Encode(body)
}
