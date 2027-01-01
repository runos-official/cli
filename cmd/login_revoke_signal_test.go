//go:build unix

package cmd

import (
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

const malformedTokens = `{"access_token":"at_new","refresh_token":"rt_new","expires_in":"bad"}`

func TestInterruptDuringDiscard(t *testing.T) {
	binary := cursorGuardBinary(t)
	for _, tc := range []struct {
		name        string
		local, fail bool
	}{
		{"poll", false, false}, {"poll logout fails", false, true}, {"redeem", true, false}, {"redeem logout fails", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reached := make(chan struct{})
			release := make(chan struct{})
			c := newFakeConductorWith(t, func(c *fakeConductor, next http.HandlerFunc) http.HandlerFunc {

				if tc.local {
					next = browserIssuer(t, c, next)
				}
				return func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path == "/cli/logout" {
						close(reached)
						select {
						case <-release:
						case <-r.Context().Done():
							return
						}
					}
					next(w, r)
				}
			})
			unblock := sync.OnceFunc(func() { close(release) })
			defer unblock()
			c.tokenAnswer = malformedTokens
			if tc.fail {
				c.logoutStatus = http.StatusServiceUnavailable
			}
			writeConfig(t, c.server.URL, "aaaaa", true)
			before, creds := storedSignIn(t)
			args := []string{"login", "--json", "--no-browser"}
			if tc.local {
				args = []string{"login", "--json"}
			}
			p := startScript(t, binary, args...)
			select {
			case <-reached:
			case <-p.ended:
				t.Fatalf("early exit: %s %s", p.stdout.String(), p.stderr.String())
			case <-time.After(30 * time.Second):
				t.Fatal("no logout")
			}
			if err := p.command.Process.Signal(os.Interrupt); err != nil {
				t.Fatal(err)
			}
			select {
			case <-p.ended:
				t.Fatal("the process stopped during logout")
			case <-time.After(150 * time.Millisecond):
			}
			unblock()
			if code := p.end(t, stopBound); code != 1 {
				t.Errorf("exit %d", code)
			}
			if !slices.Equal(c.revokedTokens(), []string{"rt_new"}) {
				t.Errorf("logout %v", c.revokedTokens())
			}
			if strings.Contains(p.stderr.String(), "could not be revoked") != tc.fail {
				t.Errorf("stderr %s", p.stderr.String())
			}
			if after, stored := storedSignIn(t); after != before || stored != creds {
				t.Error("sign-in changed")
			}
		})
	}
}
