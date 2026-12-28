//go:build windows

package securestore

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"strings"
	"testing"
)

// requireRealCredentialManager skips a test that writes to the Credential Manager unless
// RUNOS_TEST_KEYCHAIN=1. The CI job on Windows sets it.
func requireRealCredentialManager(t *testing.T) {
	t.Helper()
	if os.Getenv("RUNOS_TEST_KEYCHAIN") != "1" {
		t.Skip("set RUNOS_TEST_KEYCHAIN=1 to run tests that write to the Windows Credential Manager")
	}
}

// A sign-in is kept, read, replaced and removed in the real Credential Manager, under a throwaway name.
func TestCredentialManagerRoundTripOnThisHost(t *testing.T) {
	requireRealCredentialManager(t)
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	service := testServicePrefix + hex.EncodeToString(b)
	open := func() Store {
		t.Helper()
		s, err := Open(Options{Service: service})
		if err != nil {
			t.Fatal(err)
		}
		if s.Kind() != "windows-credential-manager" {
			t.Fatalf("kind %q", s.Kind())
		}
		return s
	}
	const item = "acct-a.refresh"
	s := open()
	t.Cleanup(func() { _ = s.Delete(item) })

	if _, err := s.Get(item); !errors.Is(err, ErrNotFound) {
		t.Fatalf("before the first write: %v, want ErrNotFound", err)
	}
	// The second value has all byte values, and it is longer than the first.
	every := make([]byte, 2048)
	for i := range every {
		every[i] = byte(i)
	}
	for _, secret := range [][]byte{[]byte("first synthetic value"), every, []byte("short")} {
		if err := s.Set(item, secret); err != nil {
			t.Fatalf("set %d bytes: %v", len(secret), err)
		}
		got, err := open().Get(item)
		if err != nil || !bytes.Equal(got, secret) {
			t.Fatalf("read %d bytes back: got %d bytes, %v", len(secret), len(got), err)
		}
	}
	if err := s.Delete(item); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(item); !errors.Is(err, ErrNotFound) {
		t.Fatalf("after delete: %v, want ErrNotFound", err)
	}
	if err := s.Delete(item); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete: %v, want ErrNotFound", err)
	}
}

// The Credential Manager under the CLI's real service name is off limits to a test binary, even
// through the backend directly.
func TestCredentialManagerRefusesTheRealServiceInATestBinary(t *testing.T) {
	t.Setenv("RUNOS_TEST_KEYCHAIN", "1")
	w := NewWinCred("runos-cli-roid")
	var nss *NoSecureStoreError
	if _, err := w.Get("probe"); !errors.As(err, &nss) || !strings.Contains(err.Error(), "test binary") {
		t.Fatalf("Get under the real service = %v, want the test-binary refusal", err)
	}
	if err := w.Set("probe", []byte("x")); !errors.As(err, &nss) {
		t.Fatalf("Set under the real service = %v, want the test-binary refusal", err)
	}
	if err := w.Delete("probe"); !errors.As(err, &nss) {
		t.Fatalf("Delete under the real service = %v, want the test-binary refusal", err)
	}
}
