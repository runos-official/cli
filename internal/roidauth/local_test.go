package roidauth

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/runos-official/cli/internal/api"
	"github.com/runos-official/cli/internal/localsignin"
)

func TestStartAndRedeemSendTheContract(t *testing.T) {
	x := newLocalFlow(t)
	start, err := x.c.StartLocal(context.Background(), x.key, localReturn, x.attempt)
	if err != nil || start.Local == nil {
		t.Fatalf("StartLocal: %v", err)
	}
	sameForm(t, x.forms[0], map[string]string{
		"client_id": "runos-cli", "dpop_jkt": x.key.Thumbprint(), "code_challenge": x.attempt.Challenge,
		"code_challenge_method": "S256", "redirect_uri": localReturn, "state": x.attempt.State.Reveal(),
	})
	request := start.Local
	if request.ExpiresIn != 300 || !strings.HasPrefix(request.ApprovalURI, x.f.srv.URL+"/device#request=") {
		t.Fatalf("life %d, address %s", request.ExpiresIn, request.ApprovalURI)
	}

	code := x.approve(t, request)
	x.forms = nil
	tokens, err := x.c.RedeemLocal(context.Background(), x.key, request, code)
	if err != nil || tokens.AccessToken == "" || tokens.RefreshToken == "" {
		t.Fatalf("RedeemLocal: %v", err)
	}
	sameForm(t, x.forms[0], map[string]string{
		"grant_type": "authorization_code", "client_id": "runos-cli", "device_code": request.deviceCode.Reveal(),
		"code": code.Reveal(), "code_verifier": x.attempt.Verifier.Reveal(), "redirect_uri": localReturn,
	})
	hit := x.tokenHits()[0]
	if hit.Status != 200 || hit.ProofSubject != shaHex(request.deviceCode.Reveal()) || hit.ProofTarget != x.f.srv.URL+"/device/token" {
		t.Errorf("redemption: %+v", hit)
	}
	// The credential is bound to the key of the start.
	id, err := x.c.identity(context.Background(), tokens.AccessToken, x.key)
	if err != nil || id.PersonID != "p_alice" {
		t.Fatalf("identity: %v", err)
	}

	if _, err := x.c.RedeemLocal(context.Background(), x.key, request, code); err == nil {
		t.Fatal("a used code gave a second credential")
	} else if code, reason := oauthCode(err); code != "invalid_grant" || reason != "redeemed" {
		t.Errorf("a used code: %s %s", code, reason)
	}
}

func TestRoidRefusesARedemptionThatDoesNotFit(t *testing.T) {
	other, err := NewKey()
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name   string
		change func(x *localFlow, request *LocalRequest, key **Key, code *localsignin.Secret)
		reason string
	}{
		{"another key", func(_ *localFlow, _ *LocalRequest, key **Key, _ *localsignin.Secret) { *key = other }, "unknown"},
		{"another code", func(_ *localFlow, _ *LocalRequest, _ **Key, code *localsignin.Secret) {
			*code = localsignin.NewSecret("another-code-0000000000")
		}, "mismatch"},
		{"another verifier", func(_ *localFlow, r *LocalRequest, _ **Key, _ *localsignin.Secret) {
			r.attempt.Verifier = localsignin.NewAttempt().Verifier
		}, "mismatch"},
		{"another return address", func(_ *localFlow, r *LocalRequest, _ **Key, _ *localsignin.Secret) {
			r.redirectURI = "http://127.0.0.1:40124/runos-cli/callback"
		}, "mismatch"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			x := newLocalFlow(t)
			request := x.start(t)
			code := x.approve(t, request)
			bad, key, badCode := *request, x.key, code
			tt.change(x, &bad, &key, &badCode)
			_, err := x.c.RedeemLocal(context.Background(), key, &bad, badCode)
			if got, reason := oauthCode(err); got != "invalid_grant" || reason != tt.reason {
				t.Fatalf("got %v", err)
			}
			if hits := x.tokenHits(); len(hits) != 1 {
				t.Errorf("a refusal was sent %d times", len(hits))
			}
			if _, err := x.c.RedeemLocal(context.Background(), x.key, request, code); err != nil {
				t.Errorf("the right redemption afterwards: %v", err)
			}
		})
	}
}

func TestARedemptionIsTriedAgain(t *testing.T) {
	s := time.Second
	for _, tt := range []struct {
		name   string
		answer func(http.ResponseWriter)
		waits  []time.Duration
	}{
		{"an old replica", oldReplica, []time.Duration{s, 2 * s}},
		{"too many requests", tooMany, []time.Duration{7 * s, 7 * s}},
		{"a service that is not well", unwell, []time.Duration{5 * s, 5 * s}},
		{"a proxy error with no body", func(w http.ResponseWriter) { w.WriteHeader(502) }, []time.Duration{s, 2 * s}},
		{"a connection that breaks", brokenLine, []time.Duration{s, 2 * s}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			x := newLocalFlow(t)
			request := x.start(t)
			code := x.approve(t, request)
			x.first(2, tt.answer)
			tokens, err := x.c.RedeemLocal(context.Background(), x.key, request, code)
			if err != nil || tokens.RefreshToken == "" {
				t.Fatalf("RedeemLocal: %v", err)
			}
			if !slices.Equal(x.waits, tt.waits) {
				t.Errorf("waits %v, want %v", x.waits, tt.waits)
			}
			// roid takes each proof once, so each try signs a new one.
			seen := map[string]bool{}
			for _, hit := range x.tokenHits() {
				if seen[hit.ProofID] {
					t.Errorf("proof %s was sent twice", hit.ProofID)
				}
				seen[hit.ProofID] = true
			}
		})
	}
}

// The refusal of a CLI that is too old does not change by itself.
func TestAnUpdateRefusalIsNotTriedAgain(t *testing.T) {
	x := newLocalFlow(t)
	request := x.start(t)
	seen := x.first(1000, refuseWith(426, map[string]string{"error": "cli too old", "code": "cli.update_required"}))
	var tooOld *api.UpdateRequiredError
	if _, err := x.c.RedeemLocal(context.Background(), x.key, request, localsignin.NewSecret("a-code-of-sixteen")); !errors.As(err, &tooOld) {
		t.Errorf("redemption: %v", err)
	}
	if _, err := x.c.ChangeToCode(context.Background(), x.key, request); !errors.As(err, &tooOld) {
		t.Errorf("change: %v", err)
	}
	if *seen != 2 || len(x.waits) != 0 {
		t.Errorf("%d requests, waits %v", *seen, x.waits)
	}
}

func TestARedemptionStopsBeforeTheCodeEnds(t *testing.T) {
	x := newLocalFlow(t)
	request := x.start(t)
	code := x.approve(t, request)
	x.first(1000, oldReplica)
	began := x.now
	_, err := x.c.RedeemLocal(context.Background(), x.key, request, code)
	if got, _ := oauthCode(err); got != "unsupported_grant_type" {
		t.Fatalf("got %v, want the last answer", err)
	}
	if waited := x.now.Sub(began); waited > 45*time.Second || waited < 43*time.Second {
		t.Errorf("waited %v, want up to 45s", waited)
	}
	if len(x.waits) != 23 {
		t.Errorf("%d waits, want 1s and then every 2s", len(x.waits))
	}
}

// An answer that asks for a longer wait than the code lives ends the redemption at once.
func TestARedemptionDoesNotWaitPastTheCode(t *testing.T) {
	x := newLocalFlow(t)
	request := x.start(t)
	code := x.approve(t, request)
	x.first(1000, refuseWith(429, map[string]string{"error": "rate.limited"}, "Retry-After", "3600"))
	_, err := x.c.RedeemLocal(context.Background(), x.key, request, code)
	if got, _ := oauthCode(err); got != "rate.limited" || len(x.waits) != 0 {
		t.Fatalf("got %v after %v", err, x.waits)
	}
}

func TestACancelEndsARedemptionBetweenTwoTries(t *testing.T) {
	x := newLocalFlow(t)
	request := x.start(t)
	code := x.approve(t, request)
	ctx, cancel := context.WithCancel(context.Background())
	seen := x.first(1000, func(w http.ResponseWriter) { cancel(); oldReplica(w) })
	if _, err := x.c.RedeemLocal(ctx, x.key, request, code); !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
	if *seen != 1 {
		t.Errorf("%d requests after the cancel", *seen)
	}
	if _, err := x.c.RedeemLocal(ctx, x.key, request, code); !errors.Is(err, context.Canceled) || *seen != 1 {
		t.Errorf("a redemption that starts cancelled: %v, %d requests", err, *seen)
	}
}

// A redemption that is on its way is not cut off: roid can have issued the credential, and the
// caller must get it to keep it or to revoke it.
func TestACancelDuringARedemptionKeepsTheAnswer(t *testing.T) {
	x := newLocalFlow(t)
	request := x.start(t)
	code := x.approve(t, request)
	ctx, cancel := context.WithCancel(context.Background())
	x.answer(func(http.ResponseWriter, *http.Request) bool { cancel(); return false })
	tokens, err := x.c.RedeemLocal(ctx, x.key, request, code)
	if err != nil || tokens.RefreshToken == "" {
		t.Fatalf("got %v", err)
	}
}

func TestAnAnswerThatCannotBeReadComesWithItsTokens(t *testing.T) {
	x := newLocalFlow(t)
	request := x.start(t)
	seen := x.first(1000, func(w http.ResponseWriter) {
		writeJSONBody(w, map[string]any{"refresh_token": "rt_half", "expires_in": "soon"})
	})
	tokens, err := x.c.RedeemLocal(context.Background(), x.key, request, localsignin.NewSecret("a-code-of-sixteen"))
	if err == nil || tokens.RefreshToken != "rt_half" || *seen != 1 {
		t.Fatalf("got %v, token %q, %d requests", err, tokens.RefreshToken, *seen)
	}
}

// The caller tells the browser how the redemption ended as soon as this call returns, so an answer
// without both tokens is not a success.
func TestARedemptionWithoutBothTokensIsAnError(t *testing.T) {
	for name, body := range map[string]map[string]any{
		"null":                 nil,
		"an empty object":      {},
		"only a refresh token": {"refresh_token": "rt_half"},
		"only an access token": {"access_token": "at_half"},
	} {
		x := newLocalFlow(t)
		request := x.start(t)
		seen := x.first(1000, func(w http.ResponseWriter) { writeJSONBody(w, body) })
		tokens, err := x.c.RedeemLocal(context.Background(), x.key, request, localsignin.NewSecret("a-code-of-sixteen"))
		if err == nil || *seen != 1 {
			t.Errorf("%s: %v, %d requests", name, err, *seen)
		}
		// What did arrive comes back, so that the caller can revoke it.
		refresh, _ := body["refresh_token"].(string)
		access, _ := body["access_token"].(string)
		if tokens.RefreshToken != refresh || tokens.AccessToken != access {
			t.Errorf("%s: the tokens of the answer are lost", name)
		}
	}
}

func TestStartLocalWhenTheLocalWayIsNotThere(t *testing.T) {
	for _, tt := range []struct {
		status       int
		notSupported bool
	}{{401, true}, {403, true}, {404, true}, {400, false}, {429, false}, {500, false}} {
		x := newLocalFlow(t)
		x.answer(func(w http.ResponseWriter, _ *http.Request) bool {
			writeStatusJSON(w, tt.status, map[string]string{"error": "no"})
			return true
		})
		start, err := x.c.StartLocal(context.Background(), x.key, localReturn, x.attempt)
		if err == nil || start.Local != nil || errors.Is(err, ErrLocalNotSupported) != tt.notSupported {
			t.Errorf("HTTP %d: %v", tt.status, err)
		}
		if len(x.forms) != 1 {
			t.Errorf("HTTP %d: %d requests", tt.status, len(x.forms))
		}
	}
}

// Roid with the setting off, and an old replica, answer an ordinary code request. The CLI goes on
// with that request and starts no other.
func TestStartLocalGivesTheCodeRequestOfAnOldReplica(t *testing.T) {
	x := newLocalFlow(t)
	x.f.local.ActAsOldReplica(1)
	start, err := x.c.StartLocal(context.Background(), x.key, localReturn, x.attempt)
	if err != nil || start.Local != nil {
		t.Fatalf("StartLocal: %v", err)
	}
	if start.Code.UserCode != "WDJB-MJHT" || start.Code.DeviceCode == "" || start.Code.VerificationURIComplete == "" {
		t.Fatalf("code request %+v", start.Code)
	}
	x.f.approve()
	if _, err := x.c.PollDevice(context.Background(), start.Code, x.key, nil); err != nil {
		t.Fatalf("PollDevice: %v", err)
	}
	if x.f.local.Starts() != 0 || len(x.f.hitsAt(x.f.srv.URL, "/device/authorize")) != 1 {
		t.Error("the start was not one code request")
	}
}

func TestStartLocalRefusesAnAnswerThatCannotBeUsed(t *testing.T) {
	good := func() map[string]any {
		return map[string]any{"request": "local", "device_code": "dc", "expires_in": 300, "change_expires_in": 900,
			"approval_uri": "https://console.example.com/device#request=abcdefghijklmnop"}
	}
	with := func(key string, value any) map[string]any {
		m := good()
		m[key] = value
		return m
	}
	tests := map[string]map[string]any{
		"no device code":             with("device_code", ""),
		"no life":                    with("expires_in", 0),
		"no life of the change":      with("change_expires_in", 0),
		"no address":                 with("approval_uri", ""),
		"a relative address":         with("approval_uri", "/device#request=abcdefghijklmnop"),
		"another scheme":             with("approval_uri", "file:///device#request=abcdefghijklmnop"),
		"a user in the address":      with("approval_uri", "https://u@console.example.com/device#request=abcdefghijklmnop"),
		"another path":               with("approval_uri", "https://console.example.com/other#request=abcdefghijklmnop"),
		"a query":                    with("approval_uri", "https://console.example.com/device?a=1#request=abcdefghijklmnop"),
		"an empty query":             with("approval_uri", "https://console.example.com/device?#request=abcdefghijklmnop"),
		"no reference":               with("approval_uri", "https://console.example.com/device"),
		"a short reference":          with("approval_uri", "https://console.example.com/device#request=abc"),
		"a reference with an escape": with("approval_uri", "https://console.example.com/device#request=abcdefghijklmno%41"),
		"a second fragment value":    with("approval_uri", "https://console.example.com/device#request=abcdefghijklmnop&x=1"),
		"an empty answer":            {},
	}
	// The code request of Roid with the setting off, with only what the CLI needs.
	codeRequest := func() map[string]any {
		return map[string]any{"device_code": "dc", "user_code": "BCDF-GHJK", "expires_in": 300,
			"verification_uri": "https://console.example.com/device"}
	}
	for _, key := range []string{"device_code", "user_code", "verification_uri", "expires_in"} {
		body := codeRequest()
		delete(body, key)
		tests["a code request without "+key] = body
	}
	ask := func(t *testing.T, body map[string]any) (LocalStart, error) {
		x := newLocalFlow(t)
		x.answer(func(w http.ResponseWriter, _ *http.Request) bool { writeJSONBody(w, body); return true })
		return x.c.StartLocal(context.Background(), x.key, localReturn, x.attempt)
	}
	if start, err := ask(t, good()); err != nil || start.Local == nil {
		t.Fatalf("the good answer: %v", err)
	}
	if start, err := ask(t, codeRequest()); err != nil || start.Local != nil || start.Code.UserCode != "BCDF-GHJK" {
		t.Fatalf("the good code request: %v", err)
	}
	for name, body := range tests {
		if _, err := ask(t, body); err == nil || errors.Is(err, ErrLocalNotSupported) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
