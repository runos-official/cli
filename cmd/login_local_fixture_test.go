package cmd

import (
	"cmp"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/runos-official/cli/internal/roidfixture"
)

type localBrowser struct {
	fixture         roidfixture.Local
	starts, redeems atomic.Int32
	redirect        atomic.Value
	startStatus     int
	redeem, change  http.HandlerFunc
	deny, offOrigin bool
}

func (b *localBrowser) wrap(c *fakeConductor, next http.HandlerFunc) http.HandlerFunc {
	c.announcesSignInWays = true
	c.tokenAnswer = namedTokens
	b.fixture.Origin = func(*http.Request) string { return c.server.URL }
	b.fixture.Proofs = &roidfixture.Proofs{}
	b.fixture.Issue = func(string) any {
		c.mu.Lock()
		defer c.mu.Unlock()
		return json.RawMessage(cmp.Or(c.tokenAnswer, fakeTokens))
	}
	serve := b.fixture.Wrap(next)
	return func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.URL.Path == "/device/authorize" {
			b.starts.Add(1)
			if redirect := r.PostForm.Get("redirect_uri"); redirect != "" {
				b.redirect.Store(redirect)
				if b.startStatus != 0 {
					w.WriteHeader(b.startStatus)
					return
				}
				b.fixture.Console = c.server.URL
				if b.offOrigin {
					b.fixture.Console = "https://other.example.com"
				}
			}
		}
		if r.PostForm.Get("grant_type") == "urn:runos:params:oauth:grant-type:device_change" && b.change != nil {
			b.change(w, r)
			return
		}
		if r.PostForm.Get("grant_type") == "authorization_code" {
			b.redeems.Add(1)
			if b.redeem != nil {
				b.redeem(w, r)
				return
			}
		}
		serve(w, r)
	}
}

func (b *localBrowser) click(address string) (string, error) {
	if b.deny {
		return b.fixture.Deny(address)
	}
	return b.fixture.Approve(address)
}

func (b *localBrowser) approve(t *testing.T, address string) error {
	t.Helper()
	callback, err := b.click(address)
	if err != nil {
		t.Error(err)
		return err
	}
	done := make(chan struct{})
	t.Cleanup(func() { <-done })
	go func() {
		defer close(done)
		client := &http.Client{Timeout: 10 * time.Second}
		deadline := time.Now().Add(time.Minute)
		for {
			res, err := client.Get(callback)
			if err != nil {
				t.Error("browser could not return")
				return
			}
			body, err := io.ReadAll(res.Body)
			res.Body.Close()
			if strings.Contains(string(body), "Finishing the sign-in") && time.Now().Before(deadline) {
				callback = res.Request.URL.String()
				time.Sleep(time.Second)
				continue
			}
			if err != nil || res.Request.URL.RequestURI() != "/runos-cli/done" || !strings.Contains(string(body), "terminal") {
				t.Error("browser did not get the last page")
			}
			return
		}
	}()
	return nil
}

func localSetup(t *testing.T, sc signInCommand, signedIn bool, b *localBrowser) (*fakeConductor, *fakeDaemon) {
	t.Helper()
	t.Setenv("SSH_CONNECTION", "")
	t.Setenv("SSH_TTY", "")
	t.Setenv("DISPLAY", "test")
	t.Setenv("WAYLAND_DISPLAY", "")
	old := browserAvailable
	browserAvailable = func() bool { return true }
	t.Cleanup(func() { browserAvailable = old })
	return prepareSignIn(t, sc, signedIn, newFakeConductorWith(t, b.wrap))
}
