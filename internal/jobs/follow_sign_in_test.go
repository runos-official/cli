package jobs

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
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
			for _, want := range []string{"sign-in", "job goes on", "runos login", "runos jobs show " + longJobID} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("the message lacks %q: %v", want, err)
				}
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
