//go:build unix

package roidauth

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestEncryptedSessionPreflight(t *testing.T) {
	const child = "RUNOS_TEST_SESSION_PREFLIGHT"
	if os.Getenv(child) != "1" {
		// The file-size limit applies to the whole process.
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		exe, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		args := []string{"-test.run=^TestEncryptedSessionPreflight$", "-test.v"}
		cmd := exec.CommandContext(ctx, exe, args...)
		cmd.Env = append(os.Environ(), child+"=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("preflight subprocess: %v\n%s", err, out)
		} else {
			t.Log(string(out))
		}
		return
	}

	for _, operation := range []struct {
		name, endpoint string
	}{
		{name: "Bearer", endpoint: "/cli/token"},
		{name: "Login", endpoint: "/device/authorize"},
	} {
		for _, fault := range []struct {
			name    string
			install func(*testing.T, string, *Session) func()
			want    error
		}{
			{name: "unreadable item", install: damageUnrelatedEncryptedItem},
			{name: "denied staging creation", install: denyStagingCreation, want: os.ErrPermission},
			{name: "file size limit", install: limitCredentialWrite, want: unix.EFBIG},
			{name: "unusable session lock", install: blockSessionLock, want: unix.EISDIR},
		} {
			t.Run(operation.name+"/"+fault.name, func(t *testing.T) {
				issuer := newFakeRoid(t)
				path := filepath.Join(t.TempDir(), "creds.enc")
				session := newTestSession(t, issuer, openTestEncryptedStore(t, path))
				issuer.approve()
				if operation.name == "Bearer" {
					id := login(t, issuer, session)
					if err := session.Store.Delete(session.accessItem()); err != nil {
						t.Fatal(err)
					}
					fresh := newTestSession(t, issuer, session.Store)
					fresh.LockPath, fresh.Person = session.LockPath, id.PersonID
					session = fresh
				}
				attempt := func() error {
					if operation.name == "Bearer" {
						_, err := session.Bearer()
						return err
					}
					_, err := session.Login(context.Background(), nil)
					return err
				}

				repair := fault.install(t, path, session)
				before, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				if err := attempt(); err == nil || fault.want != nil && !errors.Is(err, fault.want) {
					t.Errorf("local preflight returned %v, want refusal matching %v", err, fault.want)
				}
				if calls := len(issuer.hitsAt(issuer.srv.URL, operation.endpoint)); calls != 0 {
					t.Errorf("preflight allowed %d issuer calls, want zero", calls)
				}
				after, err := os.ReadFile(path)
				if err != nil || !bytes.Equal(before, after) {
					t.Fatalf("refusal changed the committed file: %v", err)
				}
				repair()
				if err := attempt(); err != nil {
					t.Fatalf("retry after local repair: %v", err)
				}
				if calls := len(issuer.hitsAt(issuer.srv.URL, operation.endpoint)); calls != 1 {
					t.Errorf("successful retry yielded %d total issuer calls, want one", calls)
				}
				staged, err := filepath.Glob(filepath.Join(filepath.Dir(path), ".creds.enc.tmp-*"))
				if err != nil || len(staged) != 0 {
					t.Errorf("unexpected staging files after retry: %v, %v", staged, err)
				}
			})
		}
	}
}

func damageUnrelatedEncryptedItem(t *testing.T, path string, session *Session) func() {
	t.Helper()
	if err := session.Store.Set("unrelated", []byte("synthetic separate value")); err != nil {
		t.Fatal(err)
	}
	good, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	renamed := bytes.Replace(good, []byte(`"unrelated":`), []byte(`"renamed":`), 1)
	if bytes.Equal(good, renamed) {
		t.Fatal("test store is missing the unrelated item")
	}
	if err := os.WriteFile(path, renamed, 0o600); err != nil {
		t.Fatal(err)
	}
	return func() {
		t.Helper()
		if err := os.WriteFile(path, good, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func denyStagingCreation(t *testing.T, path string, _ *Session) func() {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("requires an unprivileged user for directory permissions")
	}
	dir := filepath.Dir(path)
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	return func() {
		t.Helper()
		if err := os.Chmod(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
}

func limitCredentialWrite(t *testing.T, _ string, _ *Session) func() {
	t.Helper()
	var original unix.Rlimit
	if err := unix.Getrlimit(unix.RLIMIT_FSIZE, &original); err != nil {
		t.Fatal(err)
	}
	signal.Ignore(unix.SIGXFSZ)
	restore := func() {
		t.Helper()
		if err := unix.Setrlimit(unix.RLIMIT_FSIZE, &original); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(restore)
	limited := original
	limited.Cur = 1
	if err := unix.Setrlimit(unix.RLIMIT_FSIZE, &limited); err != nil {
		t.Fatal(err)
	}
	return restore
}

func blockSessionLock(t *testing.T, _ string, session *Session) func() {
	t.Helper()
	if err := os.Remove(session.LockPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	if err := os.Mkdir(session.LockPath, 0o700); err != nil {
		t.Fatal(err)
	}
	return func() {
		t.Helper()
		if err := os.Remove(session.LockPath); err != nil {
			t.Fatal(err)
		}
	}
}
