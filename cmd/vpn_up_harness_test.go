package cmd

import (
	"bufio"
	"cmp"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/runos-official/cli/internal/auth"
	"github.com/runos-official/cli/internal/config"
	"github.com/runos-official/cli/internal/roidauth"
	"github.com/runos-official/cli/internal/vpn"

	"github.com/spf13/cobra"
)

/*
A whole `runos vpn up` with nothing real behind it.

WHY THIS EXISTS. The failures that produced FCR155, FCR160 and the "sign in twice" report all live
in the ORDER of the calls `vpn up` makes: which account each one is scoped to, and what happens when
conductor asks for a fresh sign-in halfway through. None of that is reachable from a unit test on a
pure function, and reproducing it by hand costs an account switch, a browser round trip and a real
tunnel every time. The operator said it plainly: it is hard to test the edge cases on a Mac.

So all three things `vpn up` talks to are faked, and the command itself is real:

  - CONDUCTOR, as an httptest server. Enrolment and the session mint, each scriptable per test. The
    same server is the IDENTITY SERVICE: the device sign-in, the token refresh and the logout.
  - THE DAEMON, as a unix socket speaking the same one-JSON-line-each-way protocol as the real one
    (internal/vpn/socket.go). The real daemon needs root because `up` opens a tun; this one records
    what it was asked for, which is the part these tests are about.

Every call each fake receives is recorded IN ORDER, because the ordering is the defect. An assertion
that the right requests happened in the wrong order would have passed on the broken code.
*/

// ---------------------------------------------------------------------------
// The fake conductor
// ---------------------------------------------------------------------------

// enrolReply is what the fake conductor answers one enrolment with.
type enrolReply struct {
	status   int
	deviceID string
	body     string
}

// mintReply is what the fake conductor answers one session mint with.
type mintReply struct {
	status int
	body   string
}

// fakeConductor is a scriptable conductor. Each reply slice is consumed in order, and the LAST
// entry repeats, so a test scripts only the transitions it cares about.
type fakeConductor struct {
	mu sync.Mutex

	enrolReplies []enrolReply
	mintReplies  []mintReply

	// The account the browser device-code flow signs in AS. A test changes this to make the
	// confirmation come back on a different account, which is the FCR155 shape: the same person,
	// who is not a member of the first account any more.
	signInAccount string
	// signInPerson is the person who approves in the browser.
	signInPerson string
	// tokenAnswer is what the approved sign-in gets; empty means fakeTokens.
	tokenAnswer string
	// identityAsked, when set, gets each read of who signed in, which then gets no answer.
	identityAsked chan struct{}
	// logoutStatus, when non-zero, is what the end of a sign-in answers instead of 204.
	logoutStatus int
	// renewal and profile, when set, answer the renewal of the recorded sign-in and the profile
	// read of the API server: the two reads that say if a sign-in is over.
	renewal, profile http.HandlerFunc
	// onAccounts, when set, runs before each answer to the read of the accounts.
	onAccounts func()
	// newMemberships, when set, are the accounts of the person whose token is that of newTokens.
	newMemberships []string
	// revoked holds the token of each request to end a sign-in.
	revoked []string

	// announcesSignInWays puts the signal for the new ways to sign in into the discovery document.
	announcesSignInWays bool
	// discoveryStatus, when non-zero, is what the discovery document answers instead of 200.
	discoveryStatus int
	// pendingPolls is how many token polls answer that the approval is still outstanding.
	pendingPolls int

	// memberships is what GET /user/accounts answers: the accounts the signed-in login is a member
	// of. Nil answers with signInAccount alone, which is a login with one account.
	memberships []string
	// membershipStatus, when non-zero, replaces the 200 so a test can make the list unreadable.
	membershipStatus int
	// membershipsOmitted, when non-empty, is sent as accountsOmitted alongside an empty accounts
	// list (contract C-4, ruling R8-5): a test sets this to simulate a typed credential, whose own
	// GET /user/accounts deliberately omits the lookup rather than reporting a real empty list.
	membershipsOmitted string

	// calls records every request as "verb aid[/detail]", in the order they arrived.
	calls []string

	server *httptest.Server
}

func newFakeConductor(t *testing.T) *fakeConductor {
	return newFakeConductorWith(t, nil)
}

func newFakeConductorWith(t *testing.T, wrap func(*fakeConductor, http.HandlerFunc) http.HandlerFunc) *fakeConductor {
	t.Helper()
	c := &fakeConductor{signInAccount: "aaaaa", signInPerson: fakePerson}
	mux := http.NewServeMux()

	// POST /:aid/vpn/devices  -- enrolment, account-scoped.
	// POST /:aid/vpn/devices/:id/session -- the mint, account-scoped, and the id must be one this
	// account enrolled. The real conductor's loadDevice is account-scoped and 404s otherwise, which
	// is the whole of F2.
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		switch {
		case len(parts) == 3 && parts[1] == "vpn" && parts[2] == "devices":
			c.handleEnrol(w, r, parts[0])
		case len(parts) == 5 && parts[1] == "vpn" && parts[2] == "devices" && parts[4] == "session":
			c.handleMint(w, parts[0], parts[3])
		case len(parts) == 3 && parts[1] == "account" && parts[2] == "profile" && c.profile != nil:
			c.profile(w, r)
		default:
			c.record("unexpected " + r.Method + " " + r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"no such route"}`))
		}
	})

	mux.HandleFunc("/user/accounts", func(w http.ResponseWriter, r *http.Request) {
		c.record("user-accounts")
		if c.onAccounts != nil {
			c.onAccounts()
		}
		c.mu.Lock()
		status, members, omitted := c.membershipStatus, c.memberships, c.membershipsOmitted
		if c.newMemberships != nil && strings.HasSuffix(r.Header.Get("Authorization"), " at_new") {
			members = c.newMemberships
		}
		if members == nil && omitted == "" {
			members = []string{c.signInAccount}
		}
		c.mu.Unlock()
		if status != 0 {
			respondJSON(w, status, `{"error":"membership list unavailable"}`)
			return
		}
		rows := make([]string, 0, len(members))
		for i, aid := range members {
			rows = append(rows, fmt.Sprintf(
				`{"aid":%q,"name":"Account %s","companyName":"","accountRole":"admin","isDefault":%t}`, aid, aid, i == 0,
			))
		}
		omittedField := ""
		if omitted != "" {
			omittedField = fmt.Sprintf(`,"accountsOmitted":%q`, omitted)
		}
		respondJSON(w, http.StatusOK, `{"accounts":[`+strings.Join(rows, ",")+`]`+omittedField+`}`)
	})

	// The discovery document is read before every browser sign-in. It is not recorded in calls,
	// because the order tests are about what changes state.
	mux.HandleFunc(roidauth.DiscoveryPath, func(w http.ResponseWriter, _ *http.Request) {
		c.mu.Lock()
		status, announces := c.discoveryStatus, c.announcesSignInWays
		c.mu.Unlock()
		if status != 0 {
			respondJSON(w, status, `{"error":"discovery unavailable"}`)
			return
		}
		ways := ""
		if announces {
			ways = `,"runos_cli_sign_in":["local","code"]`
		}
		respondJSON(w, http.StatusOK, fmt.Sprintf(`{"issuer":%q,"device_authorization_endpoint":%q%s}`,
			c.server.URL, c.server.URL+"/device/authorize", ways))
	})
	mux.HandleFunc("/device/authorize", func(w http.ResponseWriter, _ *http.Request) {
		c.record("device-auth initiate")
		// The session of this sign-in is open now, so this opens no second credential file.
		if err := pollAtOnce(c.server.URL, c.server.URL); err != nil {
			t.Error(err)
		}
		respondJSON(w, http.StatusOK, fmt.Sprintf(
			`{"device_code":"synthetic-device","user_code":%q,"verification_uri":%q,"verification_uri_complete":%q,"expires_in":600}`,
			fakeUserCode, c.server.URL+"/device", c.server.URL+"/device?user_code="+fakeUserCode,
		))
	})
	mux.HandleFunc("/device/token", func(w http.ResponseWriter, _ *http.Request) {
		c.mu.Lock()
		account, pending := c.signInAccount, c.pendingPolls > 0
		if pending {
			c.pendingPolls--
		}
		c.mu.Unlock()
		if pending {
			respondJSON(w, http.StatusBadRequest, `{"error":"authorization_pending"}`)
			return
		}
		c.record("device-auth poll -> " + account)
		c.mu.Lock()
		answer := cmp.Or(c.tokenAnswer, fakeTokens)
		c.mu.Unlock()
		respondJSON(w, http.StatusOK, answer)
	})
	mux.HandleFunc("/v1/me", func(w http.ResponseWriter, r *http.Request) {
		c.mu.Lock()
		person, asked := c.signInPerson, c.identityAsked
		c.mu.Unlock()
		if asked != nil {
			asked <- struct{}{}
			<-r.Context().Done()
			return
		}
		respondJSON(w, http.StatusOK, fmt.Sprintf(`{"person_id":%q}`, person))
	})
	mux.HandleFunc("/cli/token", func(w http.ResponseWriter, r *http.Request) {
		if c.renewal != nil {
			c.renewal(w, r)
			return
		}
		serveFakeIdentity(w, r)
	})
	mux.HandleFunc("/cli/logout", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Token string }
		_ = json.NewDecoder(r.Body).Decode(&in)
		c.mu.Lock()
		c.revoked = append(c.revoked, in.Token)
		status := cmp.Or(c.logoutStatus, http.StatusNoContent)
		c.mu.Unlock()
		w.WriteHeader(status)
	})

	handler := http.HandlerFunc(mux.ServeHTTP)
	if wrap != nil {
		handler = wrap(c, handler)
	}
	c.server = httptest.NewServer(handler)
	t.Cleanup(c.server.Close)
	return c
}

func (c *fakeConductor) handleEnrol(w http.ResponseWriter, r *http.Request, aid string) {
	/*
	 THE KEY IS PART OF THE CALL, so it is recorded with it.

	 Without this, "enrol aaaaa" was the whole record and nothing could tell the revoked key from
	 the rotated one. The revoked-key test asserted `rotate-key` happened and stopped there, so
	 enrolling the REVOKED key after rotating would have passed it, and its comment told the next
	 reader the opposite.
	*/
	var body struct {
		PublicKey string `json:"publicKey"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	c.record("enrol " + aid + "/" + body.PublicKey)
	reply := enrolReply{status: http.StatusOK, deviceID: "device-for-" + aid}
	c.mu.Lock()
	if len(c.enrolReplies) > 0 {
		reply = c.enrolReplies[0]
		if len(c.enrolReplies) > 1 {
			c.enrolReplies = c.enrolReplies[1:]
		}
	}
	c.mu.Unlock()
	if reply.body != "" {
		respondJSON(w, reply.status, reply.body)
		return
	}
	id := reply.deviceID
	if id == "" {
		id = "device-for-" + aid
	}
	respondJSON(w, reply.status, fmt.Sprintf(`{"device":{"id":%q,"address":"192.0.2.10/32","publicKey":"pk"}}`, id))
}

func (c *fakeConductor) handleMint(w http.ResponseWriter, aid, deviceID string) {
	c.record("mint " + aid + "/" + deviceID)
	reply := mintReply{status: http.StatusCreated}
	c.mu.Lock()
	if len(c.mintReplies) > 0 {
		reply = c.mintReplies[0]
		if len(c.mintReplies) > 1 {
			c.mintReplies = c.mintReplies[1:]
		}
	}
	c.mu.Unlock()

	// THE ACCOUNT-SCOPING RULE, copied from conductor's loadDevice: a device id belongs to the
	// account that enrolled it, and any other account gets a 404. Without this the fake would
	// happily mint for the previous account's id and F2 would be untestable.
	if reply.status == http.StatusCreated && !strings.HasSuffix(deviceID, aid) {
		respondJSON(w, http.StatusNotFound,
			fmt.Sprintf(`{"error":"VPN device %s not found in account %s"}`, deviceID, aid))
		return
	}
	if reply.body != "" {
		respondJSON(w, reply.status, reply.body)
		return
	}
	respondJSON(w, reply.status, `{"token":"session-token","sessionId":"sid","expiresAt":"2030-01-01T00:00:00Z"}`)
}

func (c *fakeConductor) record(call string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls = append(c.calls, call)
}

func (c *fakeConductor) recorded() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.calls...)
}

// signInRequiredOnMint is conductor's "confirm it is you" refusal: 403 with the machine code the
// CLI branches on.
func (c *fakeConductor) revokedTokens() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.revoked...)
}

func signInRequiredOnMint() mintReply {
	return mintReply{
		status: http.StatusForbidden,
		body:   `{"error":"A VPN session needs a sign-in from the last 5 minutes","code":"vpn.sign_in_required"}`,
	}
}

func respondJSON(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(body))
}

// ---------------------------------------------------------------------------
// The fake daemon
// ---------------------------------------------------------------------------

// fakeDaemon speaks the daemon's socket protocol: one JSON Request line in, one JSON Response line
// out (see internal/vpn/socket.go). The real Daemon cannot be used here because OpUp opens a tun
// and needs root.
type fakeDaemon struct {
	mu sync.Mutex

	// keys maps an account to the public key this machine holds for it, exactly as the real
	// daemon's per-account AccountState does. A test can pre-seed it to model a machine that has
	// been signed in to one account already.
	keys map[string]string

	// tunnelUp models the real daemon's `d.engine != nil`. It matters because `down` answers with
	// a status whether or not there was anything to take down, so a caller that wants to say "the
	// tunnel went" has to be told which it was. Default false: the daemon is a boot-start service
	// and "installed, nothing connected" is the ordinary state between sessions.
	tunnelUp bool

	// calls records every op, with the account it was scoped to, in order.
	calls []string
	// upRequests records the (account, device) pairs OpUp was asked to bring up. F3 is entirely
	// about these two agreeing with what was enrolled.
	upRequests []string

	listener net.Listener
	path     string
}

func newFakeDaemon(t *testing.T) *fakeDaemon {
	t.Helper()
	d := &fakeDaemon{keys: map[string]string{}}

	// macOS caps a unix socket path at 104 bytes and t.TempDir() paths are long, so the socket
	// goes somewhere short. Same reason as internal/vpn/socket_test.go.
	d.path = filepath.Join(os.TempDir(), fmt.Sprintf("runos-up-%d.sock", os.Getpid()+len(t.Name())))
	_ = os.Remove(d.path)

	listener, err := net.Listen("unix", d.path)
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	d.listener = listener
	t.Cleanup(func() {
		_ = listener.Close()
		_ = os.Remove(d.path)
	})

	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go d.serve(conn)
		}
	}()
	return d
}

func (d *fakeDaemon) serve(conn net.Conn) {
	defer conn.Close()
	line, err := bufio.NewReader(conn).ReadBytes('\n')
	if err != nil && len(line) == 0 {
		return
	}
	var req vpn.Request
	resp := vpn.Response{}
	if err := json.Unmarshal(line, &req); err != nil {
		resp.Error = "malformed request"
	} else {
		resp = d.handle(req)
	}
	data, _ := json.Marshal(resp)
	_, _ = conn.Write(append(data, '\n'))
}

func (d *fakeDaemon) handle(req vpn.Request) vpn.Response {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.calls = append(d.calls, string(req.Op)+" "+req.AccountID)

	switch req.Op {
	case vpn.OpIdentity:
		// Mirrors the real IdentityForAccount: a key PER ACCOUNT, minted on first use.
		key, ok := d.keys[req.AccountID]
		if !ok {
			key = "key-for-" + req.AccountID
			d.keys[req.AccountID] = key
		}
		return vpn.Response{Identity: &vpn.Identity{PublicKey: key, AccountID: req.AccountID}}
	case vpn.OpRotateKey:
		key := "rotated-key-for-" + req.AccountID
		d.keys[req.AccountID] = key
		return vpn.Response{Identity: &vpn.Identity{PublicKey: key, AccountID: req.AccountID}}
	case vpn.OpUp:
		d.upRequests = append(d.upRequests, req.AccountID+"/"+req.DeviceID)
		return vpn.Response{Status: &vpn.Status{Running: true, AccountID: req.AccountID}}
	case vpn.OpLogout, vpn.OpDown:
		// `handle` already holds d.mu, so nothing here may take it again.
		wasUp := d.tunnelUp
		d.tunnelUp = false
		return vpn.Response{Status: &vpn.Status{Running: false}, TunnelWasUp: wasUp}
	case vpn.OpStatus:
		return vpn.Response{Status: &vpn.Status{Running: d.tunnelUp}}
	case vpn.OpConnect, vpn.OpDisconnect:
		return vpn.Response{Status: &vpn.Status{Running: true, AccountID: req.AccountID}}
	default:
		return vpn.Response{Error: fmt.Sprintf("unknown op %q", req.Op)}
	}
}

func (d *fakeDaemon) recorded() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string(nil), d.calls...)
}

func (d *fakeDaemon) ups() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string(nil), d.upRequests...)
}

// ---------------------------------------------------------------------------
// The fake identity service, and the on-disk config
// ---------------------------------------------------------------------------

const (
	fakeUserCode = "DEV123"
	fakePerson   = "p_fixture"
	fakeTokens   = `{"access_token":"at_fixture","refresh_token":"rt_fixture","expires_in":600}`
)

// serveFakeIdentity answers what a saved sign-in asks the identity service: a fresh token, and the
// end of the sign-in. It reports false for any other path, and then has answered nothing.
func serveFakeIdentity(w http.ResponseWriter, r *http.Request) bool {
	switch r.URL.Path {
	case "/cli/token":
		respondJSON(w, http.StatusOK, fakeTokens)
	case "/cli/logout":
		w.WriteHeader(http.StatusNoContent)
	default:
		return false
	}
	return true
}

// withFakeIdentity puts the fake identity service in front of an API server that has none.
func withFakeIdentity(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !serveFakeIdentity(w, r) {
			next.ServeHTTP(w, r)
		}
	})
}

// signInWithoutWaiting lets a sign-in at issuer poll for the approval at once. A real one waits a
// few seconds before each question.
func signInWithoutWaiting(t *testing.T, issuer, apiURL string) {
	t.Helper()
	if err := pollAtOnce(issuer, apiURL); err != nil {
		t.Fatal(err)
	}
}

func pollAtOnce(issuer, apiURL string) error {
	session, err := auth.RoidSession(&config.Config{AuthIssuer: issuer, ConductorURL: apiURL})
	if err != nil {
		return err
	}
	session.Client.Sleep = func(time.Duration) {}
	return nil
}

// writeConfig puts a config on disk under a temp HOME. config.Load reads $HOME, so this is what
// makes the whole command run against the fakes without a seam of its own. signedIn adds a saved
// sign-in of fakePerson, for which the server at apiURL is the identity service too.
func writeConfig(t *testing.T, apiURL, accountID string, signedIn bool) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("RUNOS_API_KEY", "")
	if err := os.MkdirAll(filepath.Join(home, ".runos"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := map[string]any{
		"conductor_url": apiURL,
		"console_url":   apiURL,
		"env":           "custom",
		"account_id":    accountID,
	}
	if signedIn {
		cfg["auth_issuer"] = apiURL
		cfg["roid"] = map[string]string{"issuer": apiURL, "person_id": fakePerson, "signed_in_at": "2026-01-01T00:00:00Z"}
	}
	data, _ := json.MarshalIndent(cfg, "", "  ")
	if err := os.WriteFile(filepath.Join(home, ".runos", "config.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	if signedIn {
		t.Setenv(auth.PassphraseEnvVar, "synthetic passphrase")
		storeRoidTestPair(t, apiURL, fakePerson, "rt_fixture")
	}
}

// nameIdentityService gives a signed-out config the server at issuer as its identity service, so a
// test can run the whole browser sign-in against it.
func nameIdentityService(t *testing.T, issuer string) {
	t.Helper()
	changeConfig(t, func(cfg map[string]any) { cfg["auth_issuer"] = issuer })
	t.Setenv(auth.PassphraseEnvVar, "synthetic passphrase")
	prepareRoidStore(t)
	stubIssuerCheck(t, nil)
	signInWithoutWaiting(t, issuer, issuer)
}

// moveSignInTo makes the server at issuer the identity service of a signed-in config. The API server
// stays what it was.
func moveSignInTo(t *testing.T, issuer string) {
	t.Helper()
	changeConfig(t, func(cfg map[string]any) {
		cfg["auth_issuer"] = issuer
		cfg["roid"] = map[string]string{"issuer": issuer, "person_id": fakePerson}
	})
	storeRoidTestPair(t, issuer, fakePerson, "rt_fixture")
}

func changeConfig(t *testing.T, change func(cfg map[string]any)) {
	t.Helper()
	cfg := readConfig(t)
	change(cfg)
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(os.Getenv("HOME"), ".runos", "config.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// readConfig reads back what the command persisted, so a test can assert which account the machine
// ended up on.
func readConfig(t *testing.T) map[string]any {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(os.Getenv("HOME"), ".runos", "config.json"))
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("parse config: %v", err)
	}
	return out
}

// ---------------------------------------------------------------------------
// Driving the command
// ---------------------------------------------------------------------------

// upResult is what one `vpn up` run produced.
type upResult struct {
	stdout string
	err    error
}

// events parses the NDJSON sign-in stream a UI reads, ignoring the status document at the end.
func (r upResult) events() []SignInEventShape {
	var out []SignInEventShape
	for _, line := range strings.Split(r.stdout, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, `{"event"`) {
			continue
		}
		var e SignInEventShape
		if json.Unmarshal([]byte(line), &e) == nil {
			out = append(out, e)
		}
	}
	return out
}

// SignInEventShape is the wire shape RunOS Desktop parses. Named and asserted here so a change to
// it breaks a test in this repo rather than silently in the app.
type SignInEventShape struct {
	Event    string `json:"event"`
	DeviceID string `json:"deviceId"`
	URL      string `json:"url"`
	Reason   string `json:"reason"`
	Message  string `json:"message"`
}

// runUp runs the real `vpn up` against the fakes. `--no-browser` because no test may open one.
func runUp(t *testing.T, socketPath string, extraArgs ...string) upResult {
	t.Helper()
	var out strings.Builder

	cmd := &cobra.Command{Use: "up", RunE: runVPNUp}
	cmd.Flags().BoolP("json", "j", false, "")
	cmd.Flags().Bool("no-browser", false, "")
	cmd.Flags().Bool("non-interactive", false, "")
	cmd.Flags().String("socket", "", "")
	cmd.SetOut(&out)
	cmd.SetErr(&strings.Builder{})

	args := append([]string{"--json", "--no-browser", "--socket", socketPath}, extraArgs...)
	cmd.SetArgs(args)
	err := cmd.Execute()
	return upResult{stdout: out.String(), err: err}
}
