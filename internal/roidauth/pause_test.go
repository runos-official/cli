package roidauth

import (
	"bytes"
	"context"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/runos-official/cli/internal/localsignin"
)

func TestCancelAfterDeviceIssueRevokesOnlyTheNewCredential(t *testing.T) {
	for _, way := range []string{"direct code", "change to code"} {
		t.Run(way, func(t *testing.T) {
			f := newFakeRoid(t)
			store := newMemStore()
			old := newTestSession(t, f, store)
			login(t, f, old)
			before := maps.Clone(store.items)
			next := newTestSession(t, f, store)
			next.LockPath = old.LockPath
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			f.mu.Lock()
			oldFamily := f.refresh[string(before[old.refreshItem()])]
			f.intercept = func(w http.ResponseWriter, r *http.Request) bool {
				if r.URL.Path != "/device/token" || r.FormValue("grant_type") != deviceGrantType {
					return false
				}
				// Stop the sign-in after issue but before the response reaches the CLI.
				reply := httptest.NewRecorder()
				f.deviceToken(reply, r)
				cancel()
				w.WriteHeader(reply.Code)
				_, _ = w.Write(reply.Body.Bytes())
				return true
			}
			f.mu.Unlock()

			var err error
			if way == "direct code" {
				_, err = next.Login(ctx, nil)
			} else {
				_, err = next.SignIn(ctx, func(ctx context.Context, key *Key) (Tokens, error) {
					start, err := next.Client.StartLocal(ctx, key, localReturn, localsignin.NewAttempt())
					if err != nil {
						return Tokens{}, err
					}
					code, err := next.Client.ChangeToCode(ctx, key, start.Local)
					if err != nil {
						return Tokens{}, err
					}
					return next.ObtainByCode(ctx, key, &code, nil)
				}, nil, nil)
			}
			if !errors.Is(err, ErrSignInInterrupted) {
				t.Errorf("sign-in returned %v, want interruption", err)
			}
			if !maps.EqualFunc(before, store.items, bytes.Equal) {
				t.Error("the stored credentials changed")
			}
			f.mu.Lock()
			defer f.mu.Unlock()
			if len(f.familyKey) != 2 || f.logouts != 1 || len(f.revoked) != 1 || oldFamily == "" || f.revoked[oldFamily] {
				t.Errorf("families %d, logouts %d, revoked %d, previous family revoked %v",
					len(f.familyKey), f.logouts, len(f.revoked), f.revoked[oldFamily])
			}
		})
	}
}

// The poll waits between two requests. A cancel must not wait for that.
func TestACancelledPollEndsBeforeTheInterval(t *testing.T) {
	f := newFakeRoid(t)
	c := NewClient(f.srv.URL)
	key, err := NewKey()
	if err != nil {
		t.Fatal(err)
	}
	start, err := c.StartDevice(key)
	if err != nil {
		t.Fatal(err)
	}
	start.Interval = 600 // a wait that no slow host can explain
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(50*time.Millisecond, cancel)
	began := time.Now()
	_, err = c.PollDevice(ctx, start, key, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v, want a cancelled poll", err)
	}
	if waited := time.Since(began); waited >= time.Minute {
		t.Fatalf("the cancelled poll ended after %v", waited)
	}
	if polls := f.hitsAt(f.srv.URL, "/device/token"); len(polls) != 0 {
		t.Fatalf("a cancelled poll sent %d requests", len(polls))
	}
}
