package securestore

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWriteFileAtomicWaitsForAReader(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := WriteFileAtomic(path, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	reader, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	closed := make(chan error, 1)
	time.AfterFunc(200*time.Millisecond, func() { closed <- reader.Close() })
	if err := WriteFileAtomic(path, []byte("new"), 0o600); err != nil {
		t.Errorf("a reader that ends: %v", err)
	}
	if err := <-closed; err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "new" {
		t.Errorf("the file holds %q, %v", got, err)
	}

	if reader, err = os.Open(path); err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	if err := WriteFileAtomic(path, []byte("newer"), 0o600); err == nil {
		t.Error("a reader that stays: want an error")
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "new" {
		t.Errorf("the file holds %q, %v, want the old content", got, err)
	}
	if left, _ := os.ReadDir(filepath.Dir(path)); len(left) != 1 {
		t.Errorf("a temp file is left: %v", left)
	}
}
