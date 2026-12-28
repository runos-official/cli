package roidauth

import (
	"errors"
	"net/http"
	"testing"
)

// A refusal by the service is a verdict: it keeps its code, whatever the form of the answer.
func TestARefusedRenewalKeepsTheCodeOfTheService(t *testing.T) {
	for body, want := range map[string]string{
		`{"error":"invalid_request","error_description":"no token"}`: "invalid_request",
		`{"error":{"code":"authz.needs","reason":"mfa_required"}}`:   "authz.needs",
	} {
		f := newFakeRoid(t)
		s := newTestSession(t, f, newMemStore())
		login(t, f, s)
		f.answerRenewalsWith(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(body))
		})
		key, err := NewKey()
		if err != nil {
			t.Fatal(err)
		}

		_, err = s.Client.Refresh("cli_rt_x", key)

		var refused *Error
		if !errors.As(err, &refused) || refused.Code != want || errors.Is(err, ErrNoVerdict) {
			t.Errorf("%s: err = %v, want the refusal %s", body, err, want)
		}
	}
}

/*
A renewal that got no usable answer says nothing about the sign-in. The identity service can restart or
be busy, and a proxy or a sign-in page of a network can answer in its place. The stored sign-in stays,
and the next command uses it.
*/
func TestARenewalWithoutAUsableAnswerKeepsTheSignIn(t *testing.T) {
	const page = "<!DOCTYPE html><html><body>Accept the terms to continue</body></html>"
	for _, tc := range []struct {
		name   string
		status int
		body   string
	}{
		{"the service failing with its own error", http.StatusInternalServerError, `{"error":"server_error"}`},
		{"a proxy with no service behind it", http.StatusBadGateway, page},
		{"the service restarting", http.StatusServiceUnavailable, `{"code":"store_unavailable"}`},
		{"too many requests", http.StatusTooManyRequests, `{"error":"rate_limited"}`},
		{"a network that wants a sign-in", http.StatusNetworkAuthenticationRequired, page},
		{"a proxy that wants a sign-in", http.StatusProxyAuthRequired, page},
		{"a page in place of the service", http.StatusOK, page},
		{"an answer with no token", http.StatusOK, `{}`},
		{"an answer with no refresh token", http.StatusOK, `{"access_token":"cli_at_x","expires_in":600}`},
		{"an answer with no access token", http.StatusOK, `{"refresh_token":"cli_rt_x","expires_in":600}`},
		{"an empty answer", http.StatusOK, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeRoid(t)
			store := newMemStore()
			first := newTestSession(t, f, store)
			login(t, f, first)
			held := string(store.items[first.refreshItem()])
			if err := store.Delete(first.accessItem()); err != nil {
				t.Fatal(err)
			}
			f.answerRenewalsWith(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			})
			next := func() (string, error) {
				s := newTestSession(t, f, store)
				s.LockPath, s.Person = first.LockPath, first.Person
				return s.Bearer()
			}

			_, err := next()

			if !errors.Is(err, ErrNoVerdict) || errors.Is(err, ErrSessionEnded) || errors.Is(err, ErrNotSignedIn) {
				t.Fatalf("err = %v, want one that is no verdict on the sign-in", err)
			}
			if got := string(store.items[first.refreshItem()]); got != held {
				t.Fatal("the stored sign-in was replaced")
			}
			f.answerRenewalsWith(nil)
			if token, err := next(); err != nil || token == "" {
				t.Fatalf("the next command: token %q, err %v", token, err)
			}
		})
	}
}
