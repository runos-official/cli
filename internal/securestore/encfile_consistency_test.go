package securestore

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/runos-official/cli/internal/credentialfixture"
)

const consistencyPassphrase = "synthetic file test passphrase"

func openFileStore(t *testing.T, path string) Store {
	t.Helper()
	credentialfixture.Prepare(t, path)
	store, err := NewEncryptedFile(path, []byte(consistencyPassphrase))
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func setStoreItem(t *testing.T, store Store, item, value string) {
	t.Helper()
	if err := store.Set(item, []byte(value)); err != nil {
		t.Fatal(err)
	}
}

func checkStoreItem(t *testing.T, store Store, item, want string) {
	t.Helper()
	got, err := store.Get(item)
	if err != nil || string(got) != want {
		t.Fatalf("item %s = %q, %v, want %q", item, got, err, want)
	}
}

func TestEncryptedFileSharesFirstCreation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "private", "creds.enc")
	start := make(chan struct{})
	type result struct {
		store Store
		err   error
	}
	opened := make(chan result, 2)
	for range 2 {
		go func() {
			<-start
			store, err := NewEncryptedFile(path, []byte(consistencyPassphrase))
			opened <- result{store, err}
		}()
	}
	close(start)
	first, second := <-opened, <-opened
	for _, open := range []result{first, second} {
		if open.err != nil {
			t.Fatal(open.err)
		}
	}

	write := make(chan struct{})
	written := make(chan error, 2)
	go func() {
		<-write
		written <- first.store.Set("a", []byte("first synthetic value"))
	}()
	go func() {
		<-write
		written <- second.store.Set("b", []byte("second synthetic value"))
	}()
	close(write)
	for range 2 {
		if err := <-written; err != nil {
			t.Error(err)
		}
	}
	checkStoreItem(t, first.store, "b", "second synthetic value")
	checkStoreItem(t, second.store, "a", "first synthetic value")
	reopened := openFileStore(t, path)
	checkStoreItem(t, reopened, "a", "first synthetic value")
	checkStoreItem(t, reopened, "b", "second synthetic value")

	if runtime.GOOS != "windows" {
		for name, wanted := range map[string]os.FileMode{filepath.Dir(path): 0o700, path: 0o600, path + ".lock": 0o600} {
			info, err := os.Stat(name)
			if err != nil {
				t.Fatal(err)
			}
			if mode := info.Mode().Perm(); mode != wanted {
				t.Errorf("%s mode = %o, want %o", filepath.Base(name), mode, wanted)
			}
		}
	}
}

func TestEncryptedFileReloadsOverwritesAndDeletions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "creds.enc")
	writer := openFileStore(t, path)
	setStoreItem(t, writer, "refresh", "first refresh")
	reader := openFileStore(t, path)
	setStoreItem(t, writer, "refresh", "second refresh")
	checkStoreItem(t, reader, "refresh", "second refresh")

	if err := writer.Delete("refresh"); err != nil {
		t.Fatal(err)
	}
	setStoreItem(t, reader, "unrelated", "preserve this")
	for _, store := range []Store{writer, reader, openFileStore(t, path)} {
		if _, err := store.Get("refresh"); !errors.Is(err, ErrNotFound) {
			t.Errorf("read after deletion returned %v, want ErrNotFound", err)
		}
		if err := store.Delete("refresh"); !errors.Is(err, ErrNotFound) {
			t.Errorf("repeated deletion returned %v, want ErrNotFound", err)
		}
		checkStoreItem(t, store, "unrelated", "preserve this")
	}
}

func TestEncryptedFileRefusesChangesToUnavailableState(t *testing.T) {
	for _, change := range []string{"missing", "malformed", "different key parameters"} {
		t.Run(change, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "creds.enc")
			store := openFileStore(t, path)
			setStoreItem(t, store, "refresh", "synthetic predecessor")
			var replacement []byte
			switch change {
			case "missing":
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			case "malformed":
				replacement = []byte("unfinished file")
			case "different key parameters":
				otherPath := filepath.Join(dir, "other.enc")
				setStoreItem(t, openFileStore(t, otherPath), "refresh", "synthetic replacement")
				var err error
				replacement, err = os.ReadFile(otherPath)
				if err != nil {
					t.Fatal(err)
				}
			}
			if replacement != nil {
				if err := os.WriteFile(path, replacement, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			_, readErr := store.Get("refresh")
			writeErr := store.Set("unrelated", []byte("new value"))
			deleteErr := store.Delete("refresh")
			if readErr == nil || writeErr == nil || deleteErr == nil {
				t.Errorf("changed store accepted an operation (read %v, write %v, delete %v)", readErr, writeErr, deleteErr)
			}
			got, err := os.ReadFile(path)
			if replacement == nil {
				if !errors.Is(err, os.ErrNotExist) {
					t.Errorf("stale handle recreated the missing file: %v", err)
				}
			} else if err != nil || !bytes.Equal(got, replacement) {
				t.Errorf("stale handle overwrote the replacement file: %v", err)
			}
		})
	}
}

func TestEncryptedFileRefusesMutationsWithTheWrongPassphrase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "creds.enc")
	store := openFileStore(t, path)
	setStoreItem(t, store, "refresh", "synthetic refresh")
	wrong, err := NewEncryptedFile(path, []byte("different passphrase"))
	if err == nil {
		if err := wrong.Set("unrelated", []byte("wrong key content")); err == nil {
			t.Error("set accepted the wrong passphrase")
		}
		if err := wrong.Delete("refresh"); err == nil {
			t.Error("delete accepted the wrong passphrase")
		}
	}
	checkStoreItem(t, openFileStore(t, path), "refresh", "synthetic refresh")
}

func TestEncryptedFileReadsAndUpdatesCLI126Fixture(t *testing.T) {
	// The writer from the v1.26.0 tag created this fixture with synthetic values.
	fixture, err := os.ReadFile("testdata/v1.26.0.enc")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "creds.enc")
	if err := os.WriteFile(path, fixture, 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := NewEncryptedFile(path, []byte("synthetic legacy passphrase"))
	if err != nil {
		t.Fatal(err)
	}
	checkStoreItem(t, store, "legacy.refresh", "synthetic legacy refresh")
	checkStoreItem(t, store, "legacy.key", "synthetic legacy proof seed")
	setStoreItem(t, store, "legacy.refresh", "synthetic updated refresh")
	checkStoreItem(t, store, "legacy.key", "synthetic legacy proof seed")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, plaintext := range []string{"synthetic legacy refresh", "synthetic legacy proof seed", "synthetic updated refresh"} {
		if bytes.Contains(raw, []byte(plaintext)) {
			t.Fatal("the credential file contains a plaintext value")
		}
	}
}
