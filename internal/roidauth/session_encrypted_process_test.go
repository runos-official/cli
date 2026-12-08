package roidauth

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/runos-official/cli/internal/api"
	"github.com/runos-official/cli/internal/securestore"
)

const encryptedSessionPassphrase = "synthetic session test passphrase"

func TestEncryptedSessionsReuseFreshAccessAcrossProcesses(t *testing.T) {
	issuer := newFakeRoid(t)
	dir := t.TempDir()
	session := newTestSession(t, issuer, openTestEncryptedStore(t, filepath.Join(dir, "creds.enc")))
	session.LockPath = filepath.Join(dir, "roid.lock")
	id := login(t, issuer, session)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	for range 2 {
		process := startRefreshProcess(t, ctx, dir, issuer.srv.URL, issuer.srv.URL, id.PersonID, "run")
		process.expect(t, "opened")
		process.advance(t)
		process.expect(t, "starting")
		process.expect(t, "signed in")
		process.wait(t)
	}
	if calls := len(issuer.hitsAt(issuer.srv.URL, "/cli/token")); calls != 0 {
		t.Fatalf("two fresh processes sent %d refresh exchanges, want zero", calls)
	}
}

func TestEncryptedSessionsUseTheCommittedRefreshAcrossProcesses(t *testing.T) {
	for _, tc := range []struct {
		name     string
		lifetime int
		splitAPI bool
		pause    string
	}{
		{name: "same API", lifetime: 600, pause: "pause"},
		{name: "short successor", lifetime: 25, pause: "pause"},
		{name: "different API mappings", lifetime: 600, splitAPI: true, pause: "pause"},
		{name: "still valid after delayed refresh commit", lifetime: 31, pause: "pause-refresh-write"},
		{name: "still valid after delayed access publication", lifetime: 31, pause: "pause-access-write"},
		{name: "delayed access publication with a failed stamp", lifetime: 31, pause: "pause-access-write-fail-stamp"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			exerciseConcurrentRefresh(t, tc.lifetime, tc.splitAPI, tc.pause)
		})
	}
}

func exerciseConcurrentRefresh(t *testing.T, lifetime int, splitAPI bool, pause string) {
	t.Helper()
	issuer := newFakeRoid(t)
	secondAPI := issuer.srv.URL
	if splitAPI {
		issuer.allowBothIdentityOrigins = true
		issuer.splitAPIHost()
		secondAPI = issuer.api.URL
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "creds.enc")
	store := openTestEncryptedStore(t, path)
	session := newTestSession(t, issuer, store)
	session.LockPath = filepath.Join(dir, "roid.lock")
	id := login(t, issuer, session)
	if err := store.Delete(session.accessItem()); err != nil {
		t.Fatal(err)
	}
	issuer.mu.Lock()
	issuer.accessTTL = lifetime
	issuer.mu.Unlock()
	stale := openTestEncryptedStore(t, path)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	first := startRefreshProcess(t, ctx, dir, issuer.srv.URL, issuer.srv.URL, id.PersonID, pause)
	second := startRefreshProcess(t, ctx, dir, issuer.srv.URL, secondAPI, id.PersonID, "run")
	first.expect(t, "opened")
	second.expect(t, "opened")
	first.advance(t)
	first.expect(t, "starting")
	first.expect(t, "locked")
	if pause != "pause" {
		// Let a 31-second token enter its 30-second margin while its write is held.
		time.Sleep(2 * time.Second)
	}
	second.advance(t)
	second.expect(t, "starting")
	first.advance(t)
	first.expect(t, "signed in")
	second.expect(t, "signed in")
	first.wait(t)
	second.wait(t)

	issuer.mu.Lock()
	refreshes, revoked := issuer.refreshes, len(issuer.revoked)
	issuer.mu.Unlock()
	if refreshes != 1 || revoked != 0 {
		t.Fatalf("issuer recorded %d successful rotations and %d revoked families, want 1 and 0", refreshes, revoked)
	}

	items := []string{session.refreshItem(), session.keyItem(), session.accessItem()}
	if err := session.Logout(); err != nil {
		t.Fatal(err)
	}
	if err := stale.Set("unrelated", []byte("independent setting")); err != nil {
		t.Fatal(err)
	}
	reader := openTestEncryptedStore(t, path)
	for _, item := range items {
		if _, err := reader.Get(item); !errors.Is(err, securestore.ErrNotFound) {
			t.Fatalf("credential item after sign-out and stale write: %v", err)
		}
	}
	issuer.mu.Lock()
	revoked = len(issuer.revoked)
	issuer.mu.Unlock()
	if revoked != 1 {
		t.Fatalf("sign-out revoked %d families, want 1", revoked)
	}
}

func openTestEncryptedStore(t *testing.T, path string) securestore.Store {
	t.Helper()
	store, err := securestore.NewEncryptedFile(path, []byte(encryptedSessionPassphrase))
	if err != nil {
		t.Fatal(err)
	}
	return store
}

type refreshProcess struct {
	cmd   *exec.Cmd
	input io.WriteCloser
	lines *bufio.Scanner
}

func startRefreshProcess(t *testing.T, ctx context.Context, dir, issuer, apiURL, person, mode string) *refreshProcess {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, exe, "-test.run=^TestEncryptedRefreshProcess$", "--", dir, issuer, apiURL, person, mode)
	cmd.Stderr = os.Stderr
	input, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	output, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cmd.ProcessState == nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	})
	return &refreshProcess{cmd: cmd, input: input, lines: bufio.NewScanner(output)}
}

func (p *refreshProcess) expect(t *testing.T, want string) {
	t.Helper()
	if !p.lines.Scan() || p.lines.Text() != want {
		t.Errorf("helper output %q, want %q (read error: %v)", p.lines.Text(), want, p.lines.Err())
		p.wait(t)
		t.FailNow()
	}
}

func (p *refreshProcess) advance(t *testing.T) {
	t.Helper()
	if _, err := fmt.Fprintln(p.input, "continue"); err != nil {
		t.Fatal(err)
	}
}

func (p *refreshProcess) wait(t *testing.T) {
	t.Helper()
	for p.lines.Scan() {
		t.Log(p.lines.Text())
	}
	if err := p.cmd.Wait(); err != nil {
		t.Fatal(err)
	}
}

func TestEncryptedRefreshProcess(t *testing.T) {
	if len(os.Args) != 8 || os.Args[2] != "--" {
		return
	}
	dir, issuer, apiURL, person, mode := os.Args[3], os.Args[4], os.Args[5], os.Args[6], os.Args[7]
	store := openTestEncryptedStore(t, filepath.Join(dir, "creds.enc"))
	issuerURL, err := url.Parse(issuer)
	if err != nil {
		t.Fatal(err)
	}
	apiOrigin, err := url.Parse(apiURL)
	if err != nil {
		t.Fatal(err)
	}
	InstallProofTransport()
	session := &Session{Issuer: issuer, Person: person, LockPath: filepath.Join(dir, "roid.lock"), Client: NewClientWithAPI(issuer, apiURL), ProofHosts: []string{issuerURL.Host, apiOrigin.Host}}
	input := bufio.NewScanner(os.Stdin)
	switch mode {
	case "pause":
		store = &pausedRefreshStore{Store: store, input: input, readItem: session.refreshItem()}
	case "pause-refresh-write":
		store = &pausedRefreshStore{Store: store, input: input, writeItem: session.refreshItem()}
	case "pause-access-write", "pause-access-write-fail-stamp":
		store = &pausedRefreshStore{Store: store, input: input, writeItem: session.accessItem(), failStamp: mode == "pause-access-write-fail-stamp"}
	}
	session.Store = store
	fmt.Println("opened")
	if !input.Scan() {
		t.Fatal("helper did not get the start signal")
	}
	request, err := session.observeAccessRequest()
	if err != nil {
		t.Fatal(err)
	}
	fmt.Println("starting")
	token, _, err := session.bearerFor(request)
	if err != nil {
		t.Fatalf("sign-in check failed: %v", err)
	}
	result, err := api.NewClient(apiURL).Do(http.MethodGet, "/v1/me", token, nil)
	var identity Identity
	if err != nil || !result.OK() || result.Decode(&identity) != nil || identity.PersonID != person {
		t.Fatalf("protected identity read failed: %v", err)
	}
	fmt.Println("signed in")
}

type pausedRefreshStore struct {
	securestore.Store
	input         *bufio.Scanner
	readItem      string
	writeItem     string
	committedItem string
	failStamp     bool
}

func (s *pausedRefreshStore) Get(item string) ([]byte, error) {
	if item == s.readItem {
		if err := s.pause(); err != nil {
			return nil, err
		}
	}
	return s.Store.Get(item)
}

func (s *pausedRefreshStore) Set(item string, secret []byte) error {
	if s.failStamp && item == s.committedItem {
		return errors.New("synthetic failure after the access write committed")
	}
	if item == s.writeItem {
		s.writeItem = ""
		if err := s.pause(); err != nil {
			return err
		}
	}
	if err := s.Store.Set(item, secret); err != nil {
		return err
	}
	s.committedItem = item
	return nil
}

func (s *pausedRefreshStore) pause() error {
	fmt.Println("locked")
	if !s.input.Scan() {
		return errors.New("helper did not get the commit signal")
	}
	return nil
}
