package securestore

import (
	"errors"
	"os"
	"path/filepath"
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
		})
	}
}
