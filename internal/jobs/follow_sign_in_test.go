package jobs

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/runos-official/cli/internal/auth"
)

const longJobID = "55555555-5555-4555-8555-555555555555"

// longJobServer serves a running job on the general routes or the progress route. The bearer
// "first" is good for goodReads reads and is refused after that, as a sign-in that ran out. The
// bearer "second" always works, and the job completes on its second read with it.
func longJobServer(t *testing.T, goodReads int32) *httptest.Server {
	t.Helper()
	var first, second atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		status := "running"
		switch r.Header.Get("Authorization") {
		case "Bearer first":
			if first.Add(1) > goodReads {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error":"Invalid token"}`))
				return
			}
		case "Bearer second":
			if second.Add(1) > 2 {
				status = "completed"
			}
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "/workitems"):
			_, _ = w.Write([]byte(`{"jobId":"` + longJobID + `","workItems":[],"hasMore":false}`))
		case strings.HasSuffix(r.URL.Path, "/deployment-progress"):
			_, _ = w.Write([]byte(`{"jobId":"` + longJobID + `","state":"` + status + `","stages":[]}`))
		default:
			_, _ = w.Write([]byte(`{"id":"` + longJobID + `","status":"` + status + `"}`))
		}
	}))
	t.Cleanup(server.Close)
	return server
}

// signedInService is the service of a real command, signed in with the bearer "first".
func signedInService(t *testing.T, url string) *Service {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("RUNOS_ACCOUNT_ID", "aaaaa")
	t.Setenv("RUNOS_API_URL", url)
	t.Setenv("RUNOS_API_KEY", "first")
	svc, err := NewService()
	if err != nil {
		t.Fatal(err)
	}
	previous := pollInterval
	pollInterval = time.Millisecond
	t.Cleanup(func() { pollInterval = previous })
	return svc
}

// The two follows of the CLI: the general one, and the progress one that deploy uses.
var follows = map[string]func(*Service, *bytes.Buffer) error{
	"general": func(svc *Service, w *bytes.Buffer) error {
		_, err := FollowJobWithServiceToWriterResult(context.Background(), svc, longJobID, w)
		return err
	},
	"progress": func(svc *Service, w *bytes.Buffer) error {
		_, err := FollowJobProgressFirst(context.Background(), svc, longJobID, w)
		return err
	},
}

// FCR 1711: a follow held the token of its start, so a job longer than the sign-in ended in a 401.
func TestAFollowOutlivesTheTokenItStartedWith(t *testing.T) {
	for name, follow := range follows {
		t.Run(name, func(t *testing.T) {
			svc := signedInService(t, longJobServer(t, 4).URL)
			t.Setenv("RUNOS_API_KEY", "second") // what a renewal gives from now on
			var out bytes.Buffer
			if err := follow(svc, &out); err != nil {
				t.Fatalf("the follow stopped: %v", err)
			}
		})
	}
}

func TestAFollowWhoseSignInEndedSaysThatTheJobGoesOn(t *testing.T) {
	for name, follow := range follows {
		t.Run(name, func(t *testing.T) {
			svc := signedInService(t, longJobServer(t, 4).URL)
			err := follow(svc, &bytes.Buffer{})
			if err == nil {
				t.Fatal("a follow that did not see the end must not succeed")
			}
			// The variable wins over a saved sign-in, so 'runos login' alone changes nothing here.
			for _, want := range []string{"RUNOS_API_KEY", "job goes on", "runos jobs show " + longJobID} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("the message lacks %q: %v", want, err)
				}
			}
			if strings.Contains(err.Error(), "runos login") {
				t.Errorf("the message sends the reader to a sign-in that the variable overrides: %v", err)
			}
			if strings.Contains(err.Error(), "{") {
				t.Errorf("the message holds the raw answer: %v", err)
			}
		})
	}
}

// A credential that never worked is not a sign-in that ended: the answer of the server stays.
func TestARefusedFirstReadKeepsItsOwnMessage(t *testing.T) {
	for name, follow := range follows {
		t.Run(name, func(t *testing.T) {
			svc := signedInService(t, longJobServer(t, 0).URL)
			err := follow(svc, &bytes.Buffer{})
			if err == nil || !strings.Contains(err.Error(), "Invalid token") || strings.Contains(err.Error(), "job goes on") {
				t.Fatalf("err = %v", err)
			}
		})
	}
}

func TestTheEndOfAFollowNamesWhatStoppedTheRenewal(t *testing.T) {
	for name, tc := range map[string]struct {
		cause        error
		want, absent string
	}{
		"refused":    {fmt.Errorf("%w: INVALID_REFRESH_TOKEN", auth.ErrCredentialRefused), "no longer accepted", "could not be renewed"},
		"ended":      {fmt.Errorf("%w: the session has ended", auth.ErrNotAuthenticated), "Run 'runos login'", "could not be renewed"},
		"no network": {fmt.Errorf("%w: no route", auth.ErrNetworkUnreachable), "could not be renewed", "no longer accepted"},
	} {
		t.Run(name, func(t *testing.T) {
			svc := signedInService(t, longJobServer(t, 4).URL)
			t.Setenv("RUNOS_API_KEY", "")
			svc.renew = func() (string, error) { return "", tc.cause }
			err := follows["general"](svc, &bytes.Buffer{})
			if !errors.Is(err, tc.cause) {
				t.Fatalf("err = %v, want the cause in it", err)
			}
			for _, want := range []string{tc.want, tc.cause.Error(), "job goes on", "runos jobs show " + longJobID} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("the message lacks %q: %v", want, err)
				}
			}
			if strings.Contains(err.Error(), tc.absent) {
				t.Errorf("the message says %q: %v", tc.absent, err)
			}
		})
	}
}

// One 401 gives one renewal and one more request. A renewed token that is refused too ends the
// renewals, so a caller that goes on reading does not ask for a new token each second.
func TestOne401GivesOneRenewalAndOneMoreRequest(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if requests.Add(1) > 1 {
			w.WriteHeader(http.StatusUnauthorized)
		}
	}))
	t.Cleanup(server.Close)
	svc := signedInService(t, server.URL)
	renewals := 0
	svc.renew = func() (string, error) { renewals++; return "second", nil }

	if _, _, err := svc.get(longJobID, server.URL, 100); err != nil {
		t.Fatal(err)
	}
	var ended *SignInEndedError
	if _, _, err := svc.get(longJobID, server.URL, 100); !errors.As(err, &ended) {
		t.Fatalf("err = %v", err)
	}
	if renewals != 1 || requests.Load() != 3 {
		t.Errorf("%d renewals and %d requests, want 1 and 3", renewals, requests.Load())
	}
	if _, _, err := svc.get(longJobID, server.URL, 100); !errors.As(err, &ended) {
		t.Fatalf("err = %v", err)
	}
	if renewals != 1 || requests.Load() != 4 {
		t.Errorf("after the refusal: %d renewals and %d requests, want 1 and 4", renewals, requests.Load())
	}
}
