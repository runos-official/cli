package cmd

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/runos-official/cli/internal/localsignin"
	"github.com/runos-official/cli/internal/roidauth"
)

func (b *localBrowser) checkOutput(t *testing.T, run signInRun) {
	t.Helper()
	for _, secret := range b.fixture.Secrets() {
		if strings.Contains(run.stdout+run.stderr, secret) || run.err != nil && strings.Contains(run.err.Error(), secret) {
			t.Error("secret in output")
		}
	}
	if redirect := b.redirect.Load(); redirect != nil {
		u, err := url.Parse(redirect.(string))
		if err != nil {
			t.Fatal(err)
		}
		if conn, err := net.DialTimeout("tcp", u.Host, time.Second); err == nil {
			conn.Close()
			t.Error("listener still open")
		}
	}
}

func TestLocalSignIn(t *testing.T) {
	for _, sc := range signInCommands() {
		t.Run(sc.name, func(t *testing.T) {
			b := &localBrowser{}
			c, d := localSetup(t, sc, sc.name == "vpn up", b)
			account := "aaaaa"
			if sc.name == "account switch" {
				account = "zzzzz"
				c.newMemberships = []string{account}
			}
			run := runWithBrowser(t, sc, d, func(address string) error { return b.approve(t, address) })
			b.checkOutput(t, run)
			if run.err != nil || len(run.opened) != 1 || b.starts.Load() != 1 || b.redeems.Load() != 1 || len(b.fixture.Secrets()) != 3 {
				t.Fatalf("sign-in: %v, opened %d, starts %d, redeemed %d", run.err, len(run.opened), b.starts.Load(), b.redeems.Load())
			}
			if !strings.Contains(run.stdout, "Bob Example (bob@example.com)") || !strings.Contains(run.stdout, "Account "+account) || strings.Contains(run.stdout+run.stderr, fakeUserCode) {
				t.Error(run.stdout)
			}
			if got := readConfig(t)["account_id"]; got != account {
				t.Errorf("account %v", got)
			}
		})
	}
}

func TestLocalEvents(t *testing.T) {
	sc := signInCommands()[0]
	b := &localBrowser{}
	_, d := localSetup(t, sc, false, b)
	run := runWithBrowser(t, sc, d, func(address string) error { return b.approve(t, address) }, "json")
	b.checkOutput(t, run)
	if run.err != nil {
		t.Fatal(run.err)
	}
	events := decodeEvents(t, run.stdout)
	if len(events) != 3 || len(events[0]) != 2 || events[0]["event"] != "browser_sign_in" || events[0]["url"] != run.opened[0] || events[1]["event"] != "browser_opened" || events[1]["browserOpened"] != true || events[2]["event"] != "authorized" {
		t.Fatalf("events %v", events)
	}
}

func TestLocalFailures(t *testing.T) {
	for _, tc := range []struct {
		name, reason string
		setup        func(*localBrowser)
	}{
		{"deny", "access_denied", func(b *localBrowser) { b.deny = true }},
		{"origin", "environment_mismatch", func(b *localBrowser) { b.offOrigin = true }},
		{"refused", "invalid_grant", func(b *localBrowser) {
			b.redeem = func(w http.ResponseWriter, r *http.Request) { respondJSON(w, 400, `{"error":"invalid_grant"}`) }
		}},
		{"broken connection", "invalid_grant", func(b *localBrowser) {
			b.redeem = func(w http.ResponseWriter, r *http.Request) {
				if b.redeems.Load() == 1 {
					dropConnection(w, r)
					return
				}
				respondJSON(w, 400, `{"error":"invalid_grant"}`)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sc := signInCommands()[0]
			b := &localBrowser{}
			tc.setup(b)
			c, d := localSetup(t, sc, true, b)
			before, creds := storedSignIn(t)
			run := runWithBrowser(t, sc, d, func(address string) error { return b.approve(t, address) }, "json")
			b.checkOutput(t, run)
			if run.err == nil || !strings.Contains(run.stdout, `"reason":"`+tc.reason+`"`) {
				t.Fatalf("failure: %v, %s", run.err, run.stdout)
			}
			if b.offOrigin && (len(run.opened) != 0 || strings.Contains(run.stdout+run.stderr, "other.example.com")) {
				t.Error("off-origin address exposed")
			}
			if b.redeem != nil && !strings.Contains(run.err.Error(), "--no-browser") {
				t.Error(run.err)
			}
			if after, stored := storedSignIn(t); after != before || stored != creds || len(c.revokedTokens()) != 0 {
				t.Error("sign-in changed")
			}
		})
	}
}

func TestBadSignInAnswersStopBeforeShowingACode(t *testing.T) {
	for _, tc := range []struct {
		name, ways, suffix string
		starts             int
	}{
		{"null item", `["local",null]`, "", 0},
		{"only null", `[null]`, "", 0},
		{"both and null", `["code","local",null]`, "", 0},
		{"query", `["local","code"]`, "?secret", 1},
		{"fragment", `["local","code"]`, "#secret", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var starts, polls atomic.Int32
			c := newFakeConductorWith(t, func(c *fakeConductor, next http.HandlerFunc) http.HandlerFunc {
				return func(w http.ResponseWriter, r *http.Request) {
					switch r.URL.Path {
					case roidauth.DiscoveryPath:
						respondJSON(w, 200, fmt.Sprintf(`{"issuer":%q,"device_authorization_endpoint":%q,"runos_cli_sign_in":%s}`, c.server.URL, c.server.URL+"/device/authorize", tc.ways))
					case "/device/authorize":
						starts.Add(1)
						respondJSON(w, 200, fmt.Sprintf(`{"device_code":"synthetic","user_code":%q,"verification_uri":%q,"expires_in":300}`, fakeUserCode, c.server.URL+"/device"+tc.suffix))
					case "/device/token":
						polls.Add(1)
						next(w, r)
					default:
						next(w, r)
					}
				}
			})
			sc := signInCommands()[0]
			_, d := prepareSignIn(t, sc, false, c)
			run := runSignInCommand(t, sc, d, "json")
			if run.err == nil || int(starts.Load()) != tc.starts || polls.Load() != 0 || len(run.opened) != 0 {
				t.Fatalf("starts %d, polls %d, opened %d, error %v", starts.Load(), polls.Load(), len(run.opened), run.err)
			}
			if strings.Contains(run.stdout+run.stderr+run.err.Error(), "secret") || strings.Contains(run.stdout+run.stderr, fakeUserCode) {
				t.Error("bad address or code in output")
			}
		})
	}
}

func TestLocalFallback(t *testing.T) {
	for _, tc := range []struct {
		name   string
		setup  func(*testing.T, *localBrowser)
		starts int
		open   bool
	}{
		{"SSH", func(t *testing.T, b *localBrowser) { t.Setenv("SSH_TTY", "test") }, 1, false},
		{"no display", func(t *testing.T, b *localBrowser) {
			if runtime.GOOS != "linux" {
				t.Skip("Linux display check")
			}
			t.Setenv("DISPLAY", "")
		}, 1, false},
		{"no opener", func(t *testing.T, b *localBrowser) { browserAvailable = func() bool { return false } }, 1, false},
		{"port", func(t *testing.T, b *localBrowser) {
			old := listenForLogin
			listenForLogin = func(localsignin.Secret) (*localsignin.Listener, error) { return nil, errors.New("port blocked") }
			t.Cleanup(func() { listenForLogin = old })
		}, 1, true},
		{"unsupported", func(t *testing.T, b *localBrowser) { b.startStatus = 404 }, 2, true},
		{"old replica", func(t *testing.T, b *localBrowser) { b.fixture.ActAsOldReplica(1) }, 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sc := signInCommands()[0]
			b := &localBrowser{}
			c, d := localSetup(t, sc, false, b)
			tc.setup(t, b)
			run := runWithBrowser(t, sc, d, func(string) error { return nil }, "json")
			b.checkOutput(t, run)
			if run.err != nil || int(b.starts.Load()) != tc.starts || (len(run.opened) > 0) != tc.open || !strings.Contains(run.stdout, fakeUserCode) || !slices.Contains(c.recorded(), "device-auth poll -> aaaaa") {
				t.Fatalf("fallback: %v, %s, %v", run.err, run.stdout, c.recorded())
			}
		})
	}
}

type replacementPrompt struct {
	shown chan struct{}
}

func (p replacementPrompt) Write(data []byte) (int, error) {
	if strings.Contains(string(data), "[y/N]") {
		close(p.shown)
	}
	return len(data), nil
}

func TestLocalAnotherPerson(t *testing.T) {
	for _, terminal := range []bool{true, false} {
		sc := signInCommands()[0]
		b := &localBrowser{}
		c, d := localSetup(t, sc, true, b)
		c.signInPerson = "p_other"
		c.renewal = func(w http.ResponseWriter, r *http.Request) {
			t.Error("a local approval must never check expiry through renewal")
			refusedRenewal(w, r)
		}
		c.profile = func(w http.ResponseWriter, r *http.Request) {
			t.Error("a local approval must never read the previous profile")
			w.WriteHeader(http.StatusUnauthorized)
		}
		var flags []string
		prompt := replacementPrompt{shown: make(chan struct{})}
		if terminal {
			typeAtTerminal(t, &typed{before: func() {
				select {
				case <-prompt.shown:
				case <-time.After(30 * time.Second):
					t.Error("the CLI did not ask about the other person")
				}
			}, text: "y\n"})
		} else {
			setStdinTerminal(t, false)
			flags = []string{"json"}
		}
		run := runWithBrowser(t, sc, d, func(address string) error {
			sc.command.SetErr(io.MultiWriter(sc.command.ErrOrStderr(), prompt))
			return b.approve(t, address)
		}, flags...)
		if terminal && (run.err != nil || !strings.Contains(run.stderr, "[y/N]")) {
			t.Error(run.err, run.stderr)
		}
		if !terminal && (!errors.Is(run.err, errDifferentApprover) || !strings.Contains(run.stdout, `"reason":"different_person"`) || strings.Contains(run.stderr, "[y/N]") || !slices.Equal(c.revokedTokens(), []string{"rt_new"})) {
			t.Error(run.err, run.stderr)
		}
	}
}
