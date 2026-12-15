//go:build unix

package securestore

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

func TestEncryptedFileDiscardsFailedAtomicWrite(t *testing.T) {
	const child = "RUNOS_TEST_ENCRYPTED_WRITE_FAILURE"
	if os.Getenv(child) != "1" {
		// A file-size limit affects the entire process.
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		exe, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(ctx, exe, "-test.run=^TestEncryptedFileDiscardsFailedAtomicWrite$")
		cmd.Env = append(os.Environ(), child+"=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("write failure helper: %v\n%s", err, out)
		}
		return
	}

	path := filepath.Join(t.TempDir(), "creds.enc")
	writer := openFileStore(t, path)
	setStoreItem(t, writer, "kept", "original value")
	other := openFileStore(t, path)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	var original unix.Rlimit
	if err := unix.Getrlimit(unix.RLIMIT_FSIZE, &original); err != nil {
		t.Fatal(err)
	}
	signal.Ignore(unix.SIGXFSZ)
	limited := original
	limited.Cur = 1
	if err := unix.Setrlimit(unix.RLIMIT_FSIZE, &limited); err != nil {
		t.Fatal(err)
	}
	writeErr := writer.Set("failed", []byte("uncommitted value"))
	if err := unix.Setrlimit(unix.RLIMIT_FSIZE, &original); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(writeErr, unix.EFBIG) {
		t.Fatalf("set returned %v, want the atomic writer's file-size error", writeErr)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("failed write changed the committed file: %v", err)
	}
	if _, err := writer.Get("failed"); !errors.Is(err, ErrNotFound) {
		t.Errorf("the writer can read an uncommitted item: %v", err)
	}

	setStoreItem(t, other, "kept", "value from the other writer")
	setStoreItem(t, writer, "failed", "committed on retry")
	fresh := openFileStore(t, path)
	checkStoreItem(t, fresh, "kept", "value from the other writer")
	checkStoreItem(t, fresh, "failed", "committed on retry")
}
