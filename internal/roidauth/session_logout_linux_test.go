package roidauth

import (
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/runos-official/cli/internal/securestore"
)

func TestSecretServiceLogoutClearsMalformedAccess(t *testing.T) {
	issuer := newFakeRoid(t)
	s := newTestSession(t, issuer, newMemStore())
	login(t, issuer, s)

	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("RUNOS_TEST_SECRET_DIR", dir)
	script := `#!/bin/sh
[ "$2" = service ] && [ "$3" = test-service ] && [ "$4" = account ] || exit 2
item="$RUNOS_TEST_SECRET_DIR/$5"
[ -f "$item" ] || exit 1
case "$1" in
    lookup) /bin/cat "$item" ;;
    clear) /bin/rm "$item" ;;
    *) exit 2 ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "secret-tool"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, item := range []string{s.refreshItem(), s.keyItem()} {
		raw, err := s.Store.Get(item)
		if err != nil {
			t.Fatal(err)
		}
		encoded := base64.StdEncoding.EncodeToString(raw)
		if err := os.WriteFile(filepath.Join(dir, item), []byte(encoded), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, s.accessItem()), []byte("!malformed"), 0o600); err != nil {
		t.Fatal(err)
	}
	items := []string{s.accessItem(), s.keyItem(), s.refreshItem()}
	s.Store = securestore.NewSecretService("test-service")
	if err := s.Logout(); err != nil {
		t.Errorf("logout failed: %v", err)
	}
	for _, item := range items {
		if _, err := os.Stat(filepath.Join(dir, item)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("credential item remains after logout: %v", err)
		}
	}
	if err := s.Logout(); err != nil || s.SignedInPerson() != "" {
		t.Errorf("repeat logout did not finish: %v", err)
	}
	issuer.mu.Lock()
	defer issuer.mu.Unlock()
	if issuer.logouts != 1 || len(issuer.revoked) != 1 {
		t.Errorf("logout calls and revoked families = %d and %d, want one each", issuer.logouts, len(issuer.revoked))
	}
}
