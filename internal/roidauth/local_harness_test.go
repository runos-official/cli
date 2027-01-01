package roidauth

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/runos-official/cli/internal/localsignin"
)

const (
	localReturn = "http://127.0.0.1:40123/runos-cli/callback"
	changeGrant = "urn:runos:params:oauth:grant-type:device_change"
)

// localFlow is a client, its key and the fake, with a clock that only the waits of the client move.
type localFlow struct {
	f       *fakeRoid
	c       *Client
	key     *Key
	attempt localsignin.Attempt

	now   time.Time
	waits []time.Duration
	forms []url.Values
}

func newLocalFlow(t *testing.T) *localFlow {
	t.Helper()
	x := &localFlow{f: newFakeRoid(t), attempt: localsignin.NewAttempt(), now: time.Now()}
	x.c = NewClient(x.f.srv.URL)
	x.c.Now = func() time.Time { return x.now }
	x.c.Sleep = func(d time.Duration) { x.waits, x.now = append(x.waits, d), x.now.Add(d) }
	var err error
	if x.key, err = NewKey(); err != nil {
		t.Fatal(err)
	}
	x.answer(nil)
	return x
}

// answer records each form, and lets h answer a request in place of the service.
func (x *localFlow) answer(h func(http.ResponseWriter, *http.Request) bool) {
	x.f.mu.Lock()
	defer x.f.mu.Unlock()
	x.f.intercept = func(w http.ResponseWriter, r *http.Request) bool {
		_ = r.ParseForm()
		x.forms = append(x.forms, r.PostForm)
		return h != nil && h(w, r)
	}
}

// start opens a local request and forgets what the start did.
func (x *localFlow) start(t *testing.T) *LocalRequest {
	t.Helper()
	start, err := x.c.StartLocal(context.Background(), x.key, localReturn, x.attempt)
	if err != nil || start.Local == nil {
		t.Fatalf("StartLocal: %v, local=%v", err, start.Local != nil)
	}
	x.forms = nil
	return start.Local
}

// approve clicks on the approval page and gives the code that the browser brings back.
func (x *localFlow) approve(t *testing.T, request *LocalRequest) localsignin.Secret {
	t.Helper()
	to, err := x.f.local.Approve(request.ApprovalURI)
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(to)
	if err != nil {
		t.Fatal(err)
	}
	return localsignin.NewSecret(u.Query().Get("code"))
}

func (x *localFlow) tokenHits() []fakeHit { return x.f.hitsAt(x.f.srv.URL, "/device/token") }

func oauthCode(err error) (code, reason string) {
	var e *Error
	if errors.As(err, &e) {
		return e.Code, e.Reason
	}
	return "", ""
}

func sameForm(t *testing.T, got url.Values, want map[string]string) {
	t.Helper()
	flat := map[string]string{}
	for k, v := range got {
		flat[k] = strings.Join(v, ",")
	}
	if !reflect.DeepEqual(flat, want) {
		t.Errorf("form %v, want %v", flat, want)
	}
}

func refuseWith(status int, body map[string]string, header ...string) func(http.ResponseWriter) {
	return func(w http.ResponseWriter) {
		for i := 0; i+1 < len(header); i += 2 {
			w.Header().Set(header[i], header[i+1])
		}
		writeStatusJSON(w, status, body)
	}
}

// first answers the first n requests for a token with answer.
func (x *localFlow) first(n int, answer func(http.ResponseWriter)) (seen *int) {
	seen = new(int)
	x.answer(func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/device/token" || *seen >= n {
			return false
		}
		*seen++
		answer(w)
		return true
	})
	return seen
}

var (
	oldReplica  = refuseWith(400, map[string]string{"error": "unsupported_grant_type"})
	tooMany     = refuseWith(429, map[string]string{"error": "rate.limited"}, "Retry-After", "7")
	unwell      = refuseWith(503, map[string]string{"error": "temporarily_unavailable"}, "Retry-After", "5")
	noRoomAt400 = refuseWith(400, map[string]string{"error": "temporarily_unavailable"})
	brokenLine  = func(http.ResponseWriter) { panic(http.ErrAbortHandler) }
)
