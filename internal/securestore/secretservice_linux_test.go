package securestore

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSecretServiceDistinguishesLookupFailureFromMissingItem(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	path := filepath.Join(dir, "secret-tool")
	for _, tc := range []struct {
		name, script string
		missing      bool
	}{
		{name: "missing", script: "exit 1", missing: true},
		{name: "bus failure", script: "echo 'synthetic lookup failure' >&2; exit 1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(path, []byte("#!/bin/sh\n"+tc.script+"\n"), 0o700); err != nil {
				t.Fatal(err)
			}
			_, err := NewSecretService("test-service").Get("test-item")
			if err == nil || errors.Is(err, ErrNotFound) != tc.missing {
				t.Fatalf("lookup error = %v, want missing = %t", err, tc.missing)
			}
			err = NewSecretService("test-service").Delete("test-item")
			if err == nil || errors.Is(err, ErrNotFound) != tc.missing {
				t.Fatalf("delete error = %v, want missing = %t", err, tc.missing)
			}
		})
	}
}

func TestSecretServiceReportsClearFailureAfterLookup(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	path := filepath.Join(dir, "secret-tool")
	script := "#!/bin/sh\ncase \"$1\" in lookup) printf '!invalid' ;; clear) exit 1 ;; esac\n"
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	err := NewSecretService("test-service").Delete("test-item")
	if err == nil || errors.Is(err, ErrNotFound) || !strings.Contains(err.Error(), "secret-tool clear") {
		t.Fatalf("clear failure after a successful lookup returned %v", err)
	}
}
