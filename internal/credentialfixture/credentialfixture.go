// Package credentialfixture prepares the encrypted credential file for a test. Test support only.
//
// A new credential file gets a deliberately slow key derivation. With race detection, on a
// computer without SHA-256 instructions, one open of such a file takes about 8 seconds, and a
// test with a time limit fails because of the computer it runs on. The file names the cost of
// its own key, and the store accepts a lower one down to a fixed minimum. So a test that is not
// about that cost starts from an empty file with the minimum. The product code has no switch.
package credentialfixture

import (
	"crypto/rand"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// minIterations is the lowest cost that the store accepts. The store refuses a lower one.
const minIterations = 100_000

// Prepare writes an empty credential file at path with the lowest accepted cost. The first open
// binds it to a passphrase, as it does for each empty file. It leaves an existing file alone.
func Prepare(t testing.TB, path string) {
	t.Helper()
	if _, err := os.Stat(path); err == nil {
		return
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(map[string]any{"v": 1, "salt": salt, "iter": minIterations, "items": map[string]any{}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
}
