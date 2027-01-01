package roidauth

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/runos-official/cli/internal/localsignin"
)

func TestAChangeGivesACodeRequestForTheSameKey(t *testing.T) {
	for _, tt := range []struct {
		name    string
		approve bool
		old     int
		waits   []time.Duration
	}{
		{name: "a pending request"},
		{name: "an approved request", approve: true},
		{name: "two old replicas first", approve: true, old: 2, waits: []time.Duration{2 * time.Second, 2 * time.Second}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			x := newLocalFlow(t)
			request := x.start(t)
			var code localsignin.Secret
			if tt.approve {
				code = x.approve(t, request)
			}
			x.f.local.ActAsOldReplica(tt.old)
			d, err := x.c.ChangeToCode(context.Background(), x.key, request)
			if err != nil {
				t.Fatalf("ChangeToCode: %v", err)
			}
			if !slices.Equal(x.waits, tt.waits) {
				t.Errorf("waits %v, want %v", x.waits, tt.waits)
			}
			sameForm(t, x.forms[0], map[string]string{
				"grant_type": changeGrant, "client_id": "runos-cli", "device_code": request.deviceCode.Reveal(),
			})
			if hits := x.tokenHits(); hits[len(hits)-1].ProofSubject != shaHex(request.deviceCode.Reveal()) {
				t.Error("the proof names another request")
			}
			if d.UserCode == "" || d.DeviceCode == "" || d.VerificationURI == "" || d.VerificationURIComplete != "" {
				t.Fatalf("code request %+v", d)
			}
			// The first request is dead.
			if tt.approve {
				_, err := x.c.RedeemLocal(context.Background(), x.key, request, code)
				if got, reason := oauthCode(err); got != "invalid_grant" || reason != "changed_to_code" {
					t.Errorf("redemption of the first request: %v", err)
				}
			} else if _, err := x.f.local.Approve(request.ApprovalURI); err == nil {
				t.Error("the first request can still be approved")
			}
			// The poll of the code way ends the sign-in with the key of the start.
			x.answer(nil)
			x.f.approve()
			if _, err := x.c.PollDevice(context.Background(), d, x.key, nil); err != nil {
				t.Fatalf("PollDevice: %v", err)
			}
			if x.f.local.Starts() != 1 || len(x.f.hitsAt(x.f.srv.URL, "/device/authorize")) != 1 {
				t.Error("a second request was started")
			}
		})
	}
}

func TestAChangeIsTriedAgain(t *testing.T) {
	s := time.Second
	for _, tt := range []struct {
		name   string
		answer func(http.ResponseWriter)
		waits  []time.Duration
	}{
		{"an old replica", oldReplica, []time.Duration{2 * s, 2 * s}},
		{"too many requests", tooMany, []time.Duration{7 * s, 7 * s}},
		{"no room for a new request", unwell, []time.Duration{5 * s, 5 * s}},
		{"no room, from a mixed set of replicas", noRoomAt400, []time.Duration{2 * s, 2 * s}},
		{"a connection that breaks", brokenLine, []time.Duration{2 * s, 2 * s}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			x := newLocalFlow(t)
			request := x.start(t)
			x.first(2, tt.answer)
			if _, err := x.c.ChangeToCode(context.Background(), x.key, request); err != nil {
				t.Fatalf("ChangeToCode: %v", err)
			}
			if !slices.Equal(x.waits, tt.waits) {
				t.Errorf("waits %v, want %v", x.waits, tt.waits)
			}
		})
	}
}

func TestAChangeThatRoidRefuses(t *testing.T) {
	refusal := func(code, reason string) func(http.ResponseWriter) {
		return refuseWith(400, map[string]string{"error": code, "reason": reason})
	}
	for _, tt := range []struct {
		name          string
		answer        func(http.ResponseWriter)
		denied, ended bool
	}{
		{"denied", refusal("access_denied", "denied"), true, false},
		{"changed before", refusal("invalid_grant", "changed_to_code"), false, true},
		{"redeemed", refusal("invalid_grant", "redeemed"), false, true},
		{"ended", refusal("invalid_grant", "ended"), false, true},
		{"no reason", refusal("invalid_grant", ""), false, true},
		// A proof that roid refuses gives "unknown" too, and then the first request is alive.
		{"unknown request or proof", refusal("invalid_grant", "unknown"), false, false},
		{"another refusal", refusal("invalid_request", ""), false, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			x := newLocalFlow(t)
			request := x.start(t)
			seen := x.first(1000, tt.answer)
			d, err := x.c.ChangeToCode(context.Background(), x.key, request)
			if err == nil || d.DeviceCode != "" {
				t.Fatalf("got %v", err)
			}
			if errors.Is(err, ErrLocalDenied) != tt.denied || errors.Is(err, ErrLocalEnded) != tt.ended {
				t.Errorf("got %v", err)
			}
			if got, _ := oauthCode(err); got == "" {
				t.Errorf("the answer of roid is lost: %v", err)
			}
			if *seen != 1 {
				t.Errorf("%d requests", *seen)
			}
		})
	}
}

func TestAChangeOfARequestThatTheFakeEnded(t *testing.T) {
	x := newLocalFlow(t)
	request := x.start(t)
	if _, err := x.f.local.Deny(request.ApprovalURI); err != nil {
		t.Fatal(err)
	}
	if _, err := x.c.ChangeToCode(context.Background(), x.key, request); !errors.Is(err, ErrLocalDenied) {
		t.Errorf("denied: %v", err)
	}
	x = newLocalFlow(t)
	request = x.start(t)
	if _, err := x.c.ChangeToCode(context.Background(), x.key, request); err != nil {
		t.Fatal(err)
	}
	if _, err := x.c.ChangeToCode(context.Background(), x.key, request); !errors.Is(err, ErrLocalEnded) {
		t.Errorf("a second change: %v", err)
	}
}

// A change that got no answer in time says nothing about the first request, so it is neither ended
// nor denied, and the caller must not start another request.
func TestAChangeStopsWhenTheWindowOfTheChangeEnds(t *testing.T) {
	x := newLocalFlow(t)
	request := x.start(t)
	x.first(10000, oldReplica)
	began := x.now
	_, err := x.c.ChangeToCode(context.Background(), x.key, request)
	if err == nil || errors.Is(err, ErrLocalEnded) || errors.Is(err, ErrLocalDenied) {
		t.Fatalf("got %v", err)
	}
	if waited := x.now.Sub(began); waited > 900*time.Second || waited < 895*time.Second {
		t.Errorf("waited %v, want change_expires_in", waited)
	}
}

func TestACancelEndsAChange(t *testing.T) {
	x := newLocalFlow(t)
	request := x.start(t)
	x.c.Sleep = nil // the real wait, which the context ends
	ctx, cancel := context.WithCancel(context.Background())
	longWait := refuseWith(429, map[string]string{"error": "rate.limited"}, "Retry-After", "600")
	seen := x.first(1000, func(w http.ResponseWriter) { time.AfterFunc(20*time.Millisecond, cancel); longWait(w) })
	began := time.Now()
	if _, err := x.c.ChangeToCode(ctx, x.key, request); !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
	if *seen != 1 || time.Since(began) >= time.Minute {
		t.Errorf("%d requests, %v", *seen, time.Since(began))
	}
}

func TestAChangeAnswerThatCannotBeUsed(t *testing.T) {
	for name, body := range map[string]map[string]any{
		"empty":          {},
		"query":          {"device_code": "dc", "user_code": "BCDF-GHJK", "verification_uri": "https://c.example.com/device?", "expires_in": 300},
		"fragment":       {"device_code": "dc", "user_code": "BCDF-GHJK", "verification_uri": "https://c.example.com/device#code", "expires_in": 300},
		"no user code":   {"device_code": "dc", "verification_uri": "https://c.example.com/device", "expires_in": 300},
		"no address":     {"device_code": "dc", "user_code": "BCDF-GHJK", "expires_in": 300},
		"no life":        {"device_code": "dc", "user_code": "BCDF-GHJK", "verification_uri": "https://c.example.com/device"},
		"no device code": {"user_code": "BCDF-GHJK", "verification_uri": "https://c.example.com/device", "expires_in": 300},
	} {
		x := newLocalFlow(t)
		request := x.start(t)
		seen := x.first(1000, func(w http.ResponseWriter) { writeJSONBody(w, body) })
		if d, err := x.c.ChangeToCode(context.Background(), x.key, request); err == nil || d.DeviceCode != "" || *seen != 1 {
			t.Errorf("%s: %v, %d requests", name, err, *seen)
		}
	}
}
