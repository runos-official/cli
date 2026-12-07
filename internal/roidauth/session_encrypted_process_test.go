package roidauth

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/runos-official/cli/internal/securestore"
)

const encryptedSessionPassphrase = "synthetic session test passphrase"

func TestEncryptedSessionsUseTheCommittedRefreshAcrossProcesses(t *testing.T) {
	issuer := newFakeRoid(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "creds.enc")
	store := openTestEncryptedStore(t, path)
	session := newTestSession(t, issuer, store)
	session.LockPath = filepath.Join(dir, "roid.lock")
	id := login(t, issuer, session)
	stale := openTestEncryptedStore(t, path)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	first := startRefreshProcess(t, ctx, dir, issuer.srv.URL, id.PersonID, "pause")
	second := startRefreshProcess(t, ctx, dir, issuer.srv.URL, id.PersonID, "run")
	first.expect(t, "opened")
	second.expect(t, "opened")
	first.advance(t)
	first.expect(t, "starting")
	first.expect(t, "locked")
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
	if refreshes != 2 || revoked != 0 {
		t.Fatalf("issuer recorded %d successful rotations and %d revoked families, want 2 and 0", refreshes, revoked)
	}

	items := []string{session.refreshItem(), session.keyItem()}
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

func startRefreshProcess(t *testing.T, ctx context.Context, dir, issuer, person, mode string) *refreshProcess {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, exe, "-test.run=^TestEncryptedRefreshProcess$", "--", dir, issuer, person, mode)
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
	if len(os.Args) != 7 || os.Args[2] != "--" {
		return
	}
	dir, issuer, person, mode := os.Args[3], os.Args[4], os.Args[5], os.Args[6]
	store := openTestEncryptedStore(t, filepath.Join(dir, "creds.enc"))
	session := &Session{Issuer: issuer, Person: person, LockPath: filepath.Join(dir, "roid.lock"), Client: NewClient(issuer)}
	input := bufio.NewScanner(os.Stdin)
	if mode == "pause" {
		store = &pausedRefreshStore{Store: store, input: input, refreshItem: session.refreshItem()}
	}
	session.Store = store
	fmt.Println("opened")
	if !input.Scan() {
		t.Fatal("helper did not get the start signal")
	}
	fmt.Println("starting")
	identity, err := session.Identity()
	if err != nil || identity.PersonID != person {
		t.Fatalf("sign-in check failed: %v", err)
	}
	fmt.Println("signed in")
}

type pausedRefreshStore struct {
	securestore.Store
	input       *bufio.Scanner
	refreshItem string
}

func (s *pausedRefreshStore) Get(item string) ([]byte, error) {
	if item == s.refreshItem {
		fmt.Println("locked")
		if !s.input.Scan() {
			return nil, errors.New("helper did not get the commit signal")
		}
	}
	return s.Store.Get(item)
}
