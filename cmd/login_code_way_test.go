package cmd

import (
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/roidauth"

	"github.com/spf13/cobra"
)

/*
The code way of the four commands that sign in through a browser, run as the real commands against
the fakes in vpn_up_harness_test.go.

When the sign-in service announces the new ways, the address that a person gets holds no code, so a
link alone never carries the code of the person who started the sign-in. Without the signal the
address is the one that CLI 1.28.1 uses.
*/

// signInCommand is one of the commands that can start a browser sign-in.
type signInCommand struct {
	name    string
	command *cobra.Command
	args    []string
	// prepare brings the fakes to the state in which this command reaches the sign-in.
	prepare func(c *fakeConductor)
}

func signInCommands() []signInCommand {
	return []signInCommand{
		{name: "login", command: loginCmd},
		{name: "vpn up", command: vpnUpCmd, prepare: func(c *fakeConductor) {
			c.mintReplies = []mintReply{signInRequiredOnMint(), {status: http.StatusCreated}}
		}},
		{name: "account add", command: accountAddCmd},
		// An account that the signed-in person is not a member of needs the browser.
		{name: "account switch", command: accountSwitchCmd, args: []string{"zzzzz"}},
	}
}

// signInSetup makes a config whose sign-in service is the fake, with or without a sign-in.
func signInSetup(t *testing.T, sc signInCommand, signedIn bool) (*fakeConductor, *fakeDaemon) {
	t.Helper()
	return prepareSignIn(t, sc, signedIn, newFakeConductor(t))
}

func prepareSignIn(t *testing.T, sc signInCommand, signedIn bool, conductor *fakeConductor) (*fakeConductor, *fakeDaemon) {
	t.Helper()
	daemon := newFakeDaemon(t)
	if sc.prepare != nil {
		sc.prepare(conductor)
	}
	writeConfig(t, conductor.server.URL, "aaaaa", signedIn)
	if !signedIn {
		changeConfig(t, func(cfg map[string]any) { cfg["auth_issuer"] = conductor.server.URL })
		t.Setenv("RUNOS_CREDENTIAL_PASSPHRASE", "synthetic passphrase")
		prepareRoidStore(t)
	}
	return conductor, daemon
}

type signInRun struct {
	stdout, stderr string
	opened         []string
	err            error
}

// runSignInCommand runs a real command with its own registered flags, so a flag that the command
// does not register fails the test.
func runSignInCommand(t *testing.T, sc signInCommand, daemon *fakeDaemon, flags ...string) signInRun {
	t.Helper()
	// The code tests exercise the fallback of a replica that only starts code requests.
	t.Setenv("SSH_CONNECTION", "")
	t.Setenv("SSH_TTY", "")
	t.Setenv("DISPLAY", "test")
	old := browserAvailable
	browserAvailable = func() bool { return true }
	defer func() { browserAvailable = old }()
	return runWithBrowser(t, sc, daemon, func(string) error { return nil }, flags...)
}

func runWithBrowser(t *testing.T, sc signInCommand, daemon *fakeDaemon, open func(string) error, flags ...string) signInRun {
	t.Helper()
	var run signInRun

	previousDelay, previousOpen := browserOpenDelay, launchBrowser
	browserOpenDelay = 0
	launchBrowser = func(url string) (<-chan error, error) {
		run.opened = append(run.opened, url)
		exit := make(chan error, 1)
		exit <- open(url)
		return exit, nil
	}
	defer func() { browserOpenDelay, launchBrowser = previousDelay, previousOpen }()

	// Parsing nothing adds the flags of the parent commands to Flags(), as a real run does.
	if err := sc.command.ParseFlags(nil); err != nil {
		t.Fatal(err)
	}
	set := map[string]string{"socket": daemon.path}
	for _, name := range flags {
		set[name] = "true"
	}
	for name, value := range set {
		flag := sc.command.Flags().Lookup(name)
		if flag == nil {
			t.Fatalf("runos %s has no --%s flag", sc.name, name)
		}
		previous, changed := flag.Value.String(), flag.Changed
		if err := sc.command.Flags().Set(name, value); err != nil {
			t.Fatal(err)
		}
		defer func() { _ = flag.Value.Set(previous); flag.Changed = changed }()
	}

	var out, errOut strings.Builder
	sc.command.SetOut(&out)
	sc.command.SetErr(&errOut)
	defer func() { sc.command.SetOut(nil); sc.command.SetErr(nil) }()

	// What a command writes past its own writers is output too.
	process := captureStdout(t, func() { run.err = sc.command.RunE(sc.command, sc.args) })
	run.stdout, run.stderr = out.String()+process, errOut.String()
	return run
}

var addressPattern = regexp.MustCompile(`https?://[^\s"']+`)

func addresses(run signInRun) []string {
	return addressPattern.FindAllString(run.stdout+"\n"+run.stderr, -1)
}

func forEachSignInOutput(t *testing.T, check func(t *testing.T, sc signInCommand, flags []string)) {
	t.Helper()
	for _, sc := range signInCommands() {
		for _, mode := range []struct {
			name  string
			flags []string
		}{{"text", nil}, {"json", []string{"json"}}} {
			t.Run(sc.name+" "+mode.name, func(t *testing.T) { check(t, sc, mode.flags) })
		}
	}
}

func TestWithTheSignalNoAddressHoldsTheCode(t *testing.T) {
	forEachSignInOutput(t, func(t *testing.T, sc signInCommand, flags []string) {
		conductor, daemon := signInSetup(t, sc, true)
		conductor.announcesSignInWays = true

		run := runSignInCommand(t, sc, daemon, flags...)

		want := conductor.server.URL + "/device"
		printed := addresses(run)
		if len(printed) == 0 || len(run.opened) == 0 {
			t.Fatalf("printed %v, opened %v, err %v\nstdout:\n%s\nstderr:\n%s", printed, run.opened, run.err, run.stdout, run.stderr)
		}
		for _, address := range append(printed, run.opened...) {
			if address != want {
				t.Errorf("address %q, want %q with no code", address, want)
			}
		}
		// The person still needs the code, apart from the address.
		if !strings.Contains(run.stdout+run.stderr, fakeUserCode) {
			t.Errorf("the code is not shown\nstdout:\n%s\nstderr:\n%s", run.stdout, run.stderr)
		}
	})
}

func TestWithoutTheSignalTheAddressIsTheCompleteOne(t *testing.T) {
	forEachSignInOutput(t, func(t *testing.T, sc signInCommand, flags []string) {
		conductor, daemon := signInSetup(t, sc, true)

		run := runSignInCommand(t, sc, daemon, flags...)

		want := conductor.server.URL + "/device?user_code=" + fakeUserCode
		printed := addresses(run)
		if len(printed) == 0 || len(run.opened) == 0 {
			t.Fatalf("printed %v, opened %v, err %v\nstdout:\n%s\nstderr:\n%s", printed, run.opened, run.err, run.stdout, run.stderr)
		}
		for _, address := range append(printed, run.opened...) {
			if address != want {
				t.Errorf("address %q, want %q as CLI 1.28.1 uses it", address, want)
			}
		}
	})
}

func TestApprovalAddress(t *testing.T) {
	const plain, complete = "https://console.example.com/device", "https://console.example.com/device?user_code=WDJB-MJHT"
	for _, tc := range []struct {
		name            string
		uri, completeAt string
		signal          bool
		want            string
		fails           bool
	}{
		{name: "signal", uri: plain, completeAt: complete, signal: true, want: plain},
		{name: "query", uri: complete, signal: true, fails: true},
		{name: "fragment", uri: plain + "#code", signal: true, fails: true},
		{name: "empty query", uri: plain + "?", signal: true, fails: true},
		{name: "empty fragment", uri: plain + "#", signal: true, fails: true},
		{name: "signal without the plain address", completeAt: complete, signal: true, fails: true},
		{name: "no signal", uri: plain, completeAt: complete, want: complete},
		{name: "no signal and no complete link", uri: plain, want: plain},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := approvalAddress(roidauth.DeviceStart{VerificationURI: tc.uri, VerificationURIComplete: tc.completeAt}, tc.signal)
			if err != nil && tc.uri != "" && strings.Contains(err.Error(), tc.uri) {
				t.Error("error prints the address")
			}
			if got != tc.want || (err != nil) != tc.fails {
				t.Fatalf("approvalAddress = %q, %v; want %q, failure %v", got, err, tc.want, tc.fails)
			}
		})
	}
}

// The terminal says to open the address and to type the code. It asks nobody to compare anything.
func TestTheTerminalSaysToTypeTheCode(t *testing.T) {
	for _, sc := range signInCommands() {
		t.Run(sc.name, func(t *testing.T) {
			conductor, daemon := signInSetup(t, sc, true)
			conductor.announcesSignInWays = true

			run := runSignInCommand(t, sc, daemon, "no-browser")

			said := run.stdout + run.stderr
			for _, want := range []string{"open this address", conductor.server.URL + "/device", "type this code on that page: " + fakeUserCode} {
				if !strings.Contains(said, want) {
					t.Errorf("the output does not say %q:\n%s", want, said)
				}
			}
			for _, never := range []string{"verify", "matches", "compare", "Opening browser", "Couldn't open", "A browser should open"} {
				if strings.Contains(said, never) {
					t.Errorf("the output says %q after --no-browser:\n%s", never, said)
				}
			}
			if len(run.opened) != 0 {
				t.Errorf("--no-browser opened %v", run.opened)
			}
		})
	}
}

// RunOS Desktop and coding agents read these events. Only the value of url changes.
func TestTheJSONEventsKeepTheirNamesAndKeys(t *testing.T) {
	for _, sc := range signInCommands()[:2] { // login and vpn up
		t.Run(sc.name, func(t *testing.T) {
			conductor, daemon := signInSetup(t, sc, true)
			conductor.announcesSignInWays = true
			conductor.pendingPolls = 1

			run := runSignInCommand(t, sc, daemon, "json", "no-browser")

			if run.err != nil {
				t.Fatalf("%v\nstdout:\n%s", run.err, run.stdout)
			}
			var names []string
			var events []map[string]any
			for _, line := range strings.Split(run.stdout, "\n") {
				var event map[string]any
				if json.Unmarshal([]byte(line), &event) != nil || event["event"] == nil {
					continue
				}
				events = append(events, event)
				names = append(names, event["event"].(string))
			}
			if want := []string{"device_code", "browser_opened", "pending", "authorized"}; !slices.Equal(names, want) {
				t.Fatalf("events %v, want %v", names, want)
			}
			for i, want := range [][]string{{"deviceId", "event", "url"}, {"browserOpened", "event"}, {"event"}, {"event"}} {
				if got := slices.Sorted(maps.Keys(events[i])); !slices.Equal(got, want) {
					t.Errorf("%s has keys %v, want %v", names[i], got, want)
				}
			}
			if events[0]["deviceId"] != fakeUserCode || events[0]["url"] != conductor.server.URL+"/device" {
				t.Errorf("device_code = %v", events[0])
			}
			if events[1]["browserOpened"] != false {
				t.Errorf("browser_opened = %v", events[1])
			}
		})
	}
}

// A failed discovery read is never a reason to show a link with a code.
func TestAFailedDiscoveryReadStopsEverySignIn(t *testing.T) {
	for _, sc := range signInCommands() {
		for _, state := range []struct {
			name     string
			signedIn bool
		}{{"with a sign-in", true}, {"without a sign-in", false}} {
			t.Run(sc.name+" "+state.name, func(t *testing.T) {
				conductor, daemon := signInSetup(t, sc, state.signedIn)
				conductor.discoveryStatus = http.StatusServiceUnavailable
				before := readConfig(t)

				run := runSignInCommand(t, sc, daemon)

				if run.err == nil {
					t.Fatal("the command succeeded")
				}
				// `vpn up` never creates a sign-in, so without one it stops before this step.
				if state.signedIn || sc.name != "vpn up" {
					if !strings.Contains(run.err.Error(), "could not check the RunOS identity service") {
						t.Errorf("err = %v", run.err)
					}
				}
				assertNoCall(t, conductor.recorded(), "device-auth")
				if len(run.opened) != 0 || strings.Contains(run.stdout+run.stderr, fakeUserCode) {
					t.Errorf("opened %v, output:\n%s%s", run.opened, run.stdout, run.stderr)
				}
				if after := readConfig(t); !maps.EqualFunc(before, after, sameJSON) {
					t.Errorf("the config changed from %v to %v", before, after)
				}
			})
		}
	}
}

func sameJSON(a, b any) bool {
	left, _ := json.Marshal(a)
	right, _ := json.Marshal(b)
	return string(left) == string(right)
}

// The sign-in step of `vpn up` without a sign-in, which `vpn up` itself stops short of.
func TestAFailedDiscoveryReadStopsTheVPNSignInStep(t *testing.T) {
	conductor, _ := signInSetup(t, signInCommand{}, false)
	conductor.discoveryStatus = http.StatusServiceUnavailable
	command := &cobra.Command{}
	command.Flags().BoolP("json", "j", true, "")
	command.Flags().Bool("no-browser", true, "")
	var out strings.Builder
	command.SetOut(&out)
	command.SetErr(io.Discard)

	_, _, err := signInAndReload(command)

	if err == nil || !strings.Contains(out.String(), `"reason":"identity_service_unavailable"`) {
		t.Fatalf("err = %v, stdout:\n%s", err, out.String())
	}
	assertNoCall(t, conductor.recorded(), "device-auth")
}

// announcing adds the signal to the discovery document of a gate issuer.
func announcing(origin string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != roidauth.DiscoveryPath {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer": origin, "device_authorization_endpoint": origin + "/device/authorize",
			"runos_cli_sign_in": []string{"local", "code"},
		})
	})
}

// gateProfile saves the dev profile that the gate tests use.
func gateProfile(t *testing.T) {
	t.Helper()
	isolateConfigEnv(t)
	c := savePreset(t)
	c.SetAPIURL(gateDevAPI, nil)
	c.SetConsoleURL(gateDevConsole, nil)
	c.SetAuthIssuer(gateDevIssuer)
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
}

// loginTextOutput is `runos login --no-browser` in a terminal.
func loginTextOutput(t *testing.T) (string, error) {
	t.Helper()
	command := &cobra.Command{}
	command.Flags().String("api-key", "", "")
	command.Flags().Bool("no-browser", true, "")
	command.Flags().Bool("json", false, "")
	command.Flags().String("socket", "", "")
	var out strings.Builder
	command.SetOut(&out)
	command.SetErr(&out)
	var err error
	process := captureStdout(t, func() { err = runLogin(command, nil) })
	return out.String() + process, err
}

// With the signal too, an address that is not on the Console stops the sign-in before a code shows.
func TestWithTheSignalAnAddressOffTheConsoleShowsNoCode(t *testing.T) {
	for _, mode := range []string{"json", "text"} {
		t.Run(mode, func(t *testing.T) {
			gateProfile(t)
			n := gateNetwork(t, map[string]http.Handler{
				"id.dev.example.test": announcing(gateDevIssuer, gateIssuer(gateDevIssuer, gatePresetCons)),
			})

			var said string
			var err error
			if mode == "json" {
				var events []signInEvent
				events, err = loginJSON(t)
				failures := eventsNamed(events, "error")
				if len(failures) != 1 || failures[0].Reason != "environment_mismatch" || len(events) != 1 {
					t.Fatalf("events = %+v", events)
				}
				raw, _ := json.Marshal(events)
				said = string(raw)
			} else {
				said, err = loginTextOutput(t)
			}

			if err == nil {
				t.Fatal("login succeeded with an address on another origin")
			}
			if strings.Contains(said, "ABCD-EFGH") || strings.Contains(said, gatePresetCons+"/device") {
				t.Fatalf("the code or the address was shown:\n%s", said)
			}
			if n.saw("id.dev.example.test", "/device/token") {
				t.Fatal("the token endpoint was polled for a code that was never shown")
			}
		})
	}
}

// An answer with no plain address stops the sign-in. The complete link is no substitute.
func TestWithTheSignalAMissingPlainAddressIsAnError(t *testing.T) {
	gateProfile(t)
	complete := gateDevConsole + "/device?user_code=ABCD-EFGH"
	issuer := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		respondJSON(w, http.StatusOK, `{"device_code":"dc-example","user_code":"ABCD-EFGH","expires_in":600,"verification_uri_complete":"`+complete+`"}`)
	})
	n := gateNetwork(t, map[string]http.Handler{"id.dev.example.test": announcing(gateDevIssuer, issuer)})

	events, err := loginJSON(t)

	if err == nil || len(events) != 1 || events[0].Event != "error" {
		t.Fatalf("err = %v, events = %+v", err, events)
	}
	if raw, _ := json.Marshal(events); strings.Contains(string(raw), "user_code") || strings.Contains(err.Error(), "user_code") {
		t.Fatalf("the complete link is in the output: %s / %v", raw, err)
	}
	if n.saw("id.dev.example.test", "/device/token") {
		t.Fatal("the token endpoint was polled")
	}
}

// --no-browser is on every command that signs in, with one help text.
func TestEverySignInCommandHasTheSameNoBrowserFlag(t *testing.T) {
	want := ""
	for _, sc := range signInCommands() {
		flag := sc.command.Flags().Lookup("no-browser")
		if flag == nil {
			t.Fatalf("runos %s has no --no-browser flag", sc.name)
		}
		if want == "" {
			want = flag.Usage
		}
		if flag.Usage != want {
			t.Errorf("runos %s describes --no-browser as %q, want %q", sc.name, flag.Usage, want)
		}
	}
}

// --help must not promise a browser and then say nothing about the machine that has none.
func TestLoginHelpNamesTheCodeForNoBrowser(t *testing.T) {
	for _, want := range []string{"--no-browser", "code"} {
		if !strings.Contains(loginCmd.Long, want) {
			t.Errorf("the help of login does not name %q", want)
		}
	}
}
