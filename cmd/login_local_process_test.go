//go:build unix

package cmd

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/runos-official/cli/internal/localsignin"
	"github.com/runos-official/cli/internal/signinfixture"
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
	for _, stage := range []string{"wait", "redeem", "identity"} {
		t.Run(stage, func(t *testing.T) {
			reached := make(chan struct{})
			release := make(chan struct{})
			b := &localBrowser{}
			c := newFakeConductorWith(t, func(c *fakeConductor, next http.HandlerFunc) http.HandlerFunc {
				next = browserIssuerWith(t, c, next, b)
				return func(w http.ResponseWriter, r *http.Request) {
					if stage == "identity" && r.URL.Path == "/v1/me" {
						close(reached)
						<-r.Context().Done()
						return
					}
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
			if stage != "wait" {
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

// Only a code approval can start a renewal when a program signs in as another person.
func TestInterruptLocalFallbackDuringRenewal(t *testing.T) {
	// Use a child test process so the port can be blocked without changing the host.
	if home := os.Getenv("RUNOS_TEST_BLOCK_LOGIN_PORT"); home != "" {
		t.Setenv("HOME", home)
		browserAvailable = func() bool { return true }
		listenForLogin = func(localsignin.Secret) (*localsignin.Listener, error) {
			return nil, errors.New("port blocked")
		}
		browserOpenDelay = 0
		launchBrowser = func(string) (<-chan error, error) { return nil, errors.New("no browser in a test") }
		if err := loginCmd.Flags().Set("json", "true"); err != nil {
			t.Fatal(err)
		}
		if err := runLogin(loginCmd, nil); err != nil {
			os.Exit(1)
		}
		return
	}
	t.Setenv("SSH_CONNECTION", "")
	t.Setenv("SSH_TTY", "")
	t.Setenv("DISPLAY", "test")
	b := &localBrowser{}
	reached, release, revoked := make(chan struct{}), make(chan struct{}), make(chan struct{})
	c := newFakeConductorWith(t, func(c *fakeConductor, next http.HandlerFunc) http.HandlerFunc {
		next = b.wrap(c, next)
		return func(w http.ResponseWriter, r *http.Request) {
			next(w, r)
			if r.URL.Path == "/cli/logout" {
				close(revoked)
			}
		}
	})
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	c.signInPerson = "p_other"
	c.renewal = func(w http.ResponseWriter, r *http.Request) {
		close(reached)
		<-release
		respondJSON(w, 200, `{"access_token":"at_renewed","refresh_token":"rt_rotated","expires_in":600}`)
	}
	writeConfig(t, c.server.URL, "aaaaa", true)
	before := savedRecord(t)
	// A test process loads the command list at startup. Give the child the recorded sign-in
	// only after startup, so that only the person check can renew it.
	t.Setenv("RUNOS_TEST_BLOCK_LOGIN_PORT", os.Getenv("HOME"))
	t.Setenv("HOME", t.TempDir())
	p := startScript(t, os.Args[0], "-test.run=^TestInterruptLocalFallbackDuringRenewal$")
	t.Setenv("HOME", os.Getenv("RUNOS_TEST_BLOCK_LOGIN_PORT"))
	select {
	case <-reached:
	case <-p.ended:
		t.Fatalf("early exit: %s", p.stderr.String())
	case <-time.After(30 * time.Second):
		t.Fatal("no renewal")
	}
	if err := p.command.Process.Signal(os.Interrupt); err != nil {
		t.Fatal(err)
	}
	select {
	case <-revoked:
	case <-time.After(stopBound):
		t.Fatal("no logout while renewal pending")
	}
	unblock()
	if code := p.end(t, stopBound); code != 1 || !strings.Contains(p.stdout.String(), `"reason":"cancelled"`) {
		t.Errorf("exit %d, events %s", code, p.stdout.String())
	}
	if b.redirect.Load() != nil || b.starts.Load() != 1 || !strings.Contains(p.stdout.String(), `"event":"device_code"`) {
		t.Error("expected one code request after the blocked port")
	}
	if savedRecord(t) != before || !slices.Equal(c.revokedTokens(), []string{"rt_new"}) {
		t.Error("expected the previous sign-in and only the new credential revoked")
	}
	if signinfixture.RefreshToken(t, c.server.URL, fakePerson) != "rt_rotated" {
		t.Error("lost the new refresh token")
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
