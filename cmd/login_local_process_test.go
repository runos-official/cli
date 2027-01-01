//go:build unix

package cmd

import (
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// The fake opener sends the address to the fake Console. Only the Console sees the callback.
func browserIssuer(t *testing.T, c *fakeConductor, next http.HandlerFunc) http.HandlerFunc {
	t.Helper()
	return browserIssuerWith(t, c, next, &localBrowser{})
}

func browserIssuerWith(t *testing.T, c *fakeConductor, next http.HandlerFunc, b *localBrowser) http.HandlerFunc {
	t.Helper()
	serve := b.wrap(c, next)
	dir := t.TempDir()
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	t.Setenv("DISPLAY", "test")
	t.Setenv("SSH_TTY", "")
	t.Setenv("SSH_CONNECTION", "")
	script := `#!/bin/sh
exec curl --max-time 15 --silent --data-urlencode "address=$1" "${1%%/device*}/click"
`
	for _, name := range []string{"xdg-open", "open"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
	}
	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/click" {
			if err := b.approve(t, r.FormValue("address")); err != nil {
				w.WriteHeader(400)
			}
			return
		}
		serve(w, r)
	}
}

func TestInterruptLocal(t *testing.T) {
	binary := cursorGuardBinary(t)
	for _, stage := range []string{"wait", "redeem"} {
		t.Run(stage, func(t *testing.T) {
			reached := make(chan struct{})
			release := make(chan struct{})
			b := &localBrowser{}
			c := newFakeConductorWith(t, func(c *fakeConductor, next http.HandlerFunc) http.HandlerFunc {
				next = browserIssuerWith(t, c, next, b)
				return func(w http.ResponseWriter, r *http.Request) {
					if stage == "wait" && r.URL.Path == "/click" {
						close(reached)
						return
					}
					if stage == "redeem" && r.URL.Path == "/device/token" {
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
			writeConfig(t, c.server.URL, "aaaaa", true)
			before, creds := storedSignIn(t)
			p := startScript(t, binary, "login", "--json")
			select {
			case <-reached:
			case <-p.ended:
				t.Fatalf("early exit: %s", p.stderr.String())
			case <-time.After(30 * time.Second):
				t.Fatal("sign-in did not reach " + stage)
			}
			if err := p.command.Process.Signal(os.Interrupt); err != nil {
				t.Fatal(err)
			}
			if stage == "redeem" {
				select {
				case <-p.ended:
					t.Fatal("stopped during redemption")
				case <-time.After(150 * time.Millisecond):
				}
			}
			unblock()
			if code := p.end(t, stopBound); code != 1 {
				t.Errorf("exit %d", code)
			}
			b.checkOutput(t, signInRun{stdout: p.stdout.String(), stderr: p.stderr.String()})
			if !strings.Contains(p.stdout.String(), `"reason":"cancelled"`) {
				t.Error(p.stdout.String())
			}
			var want []string
			if stage == "redeem" {
				want = []string{"rt_new"}
			}
			if !slices.Equal(c.revokedTokens(), want) {
				t.Errorf("logout %v", c.revokedTokens())
			}
			if after, stored := storedSignIn(t); after != before || stored != creds {
				t.Error("sign-in changed")
			}
		})
	}
}

func TestLocalWithoutTerminalTimesOut(t *testing.T) {
	binary := cursorGuardBinary(t)
	c := newFakeConductorWith(t, func(c *fakeConductor, next http.HandlerFunc) http.HandlerFunc {
		next = browserIssuer(t, c, next)
		return func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/device/authorize" {
				respondJSON(w, 200, `{"request":"local","device_code":"synthetic","approval_uri":"`+c.server.URL+`/device#request=abcdefghijklmnop","expires_in":1,"change_expires_in":601}`)
				return
			}
			if r.URL.Path == "/click" {
				w.WriteHeader(200)
				return
			}
			next(w, r)
		}
	})
	writeConfig(t, c.server.URL, "aaaaa", true)
	before, creds := storedSignIn(t)
	p := startScript(t, binary, "login", "--json")
	if code := p.end(t, 30*time.Second); code != 1 {
		t.Fatalf("exit %d: %s", code, p.stdout.String())
	}
	for _, output := range []string{p.stdout.String(), p.stderr.String()} {
		if !strings.Contains(output, "runos login --no-browser") || strings.Contains(output, "[y/N]") {
			t.Error(output)
		}
	}
	if !strings.Contains(p.stdout.String(), `"reason":"expired_token"`) {
		t.Error(p.stdout.String())
	}
	if after, stored := storedSignIn(t); after != before || stored != creds {
		t.Error("sign-in changed")
	}
}
