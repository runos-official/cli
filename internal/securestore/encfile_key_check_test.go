package securestore

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/runos-official/cli/internal/credentialfixture"
)

func TestEmptyEncryptedStoreKeepsItsPassphrase(t *testing.T) {
	for _, state := range []string{"new", "after last delete", "legacy empty", "after deleting legacy items"} {
		t.Run(state, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "credentials.enc")
			passphrase := []byte(consistencyPassphrase)
			if state == "legacy empty" || state == "after deleting legacy items" {
				seedLegacyFile(t, path, state == "legacy empty")
				passphrase = []byte("synthetic legacy passphrase")
			}
			if state == "after last delete" {
				credentialfixture.Prepare(t, path)
			}
			open := func() Store {
				t.Helper()
				store, err := NewEncryptedFile(path, passphrase)
				if err != nil {
					t.Fatal(err)
				}
				return store
			}
			store := open()
			if _, err := store.Get(keyCheckItem); err == nil {
				t.Error("the private key check is readable as a credential")
			}
			if err := store.Set(keyCheckItem, []byte("replacement")); err == nil {
				t.Error("the private key check accepts a caller's write")
			}
			if err := store.Delete(keyCheckItem); err == nil {
				t.Error("the private key check can be deleted as a credential")
			}
			switch state {
			case "after last delete":
				setStoreItem(t, store, "refresh", "old synthetic refresh")
				store = open()
				if err := store.Delete("refresh"); err != nil {
					t.Fatal(err)
				}
			case "after deleting legacy items":
				for _, name := range []string{"legacy.refresh", "legacy.key"} {
					if err := store.Delete(name); err != nil {
						t.Fatal(err)
					}
				}
			}
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			wrong, err := NewEncryptedFile(path, []byte("mistyped passphrase"))
			if err == nil {
				if err := wrong.Set("refresh", []byte("synthetic overwritten refresh")); err == nil {
					t.Error("a different passphrase took ownership of the empty store")
				}
			}
			after, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(before, after) {
				t.Fatalf("wrong passphrase changed the file: %v", err)
			}
			setStoreItem(t, store, "refresh", "new synthetic refresh")
			checkStoreItem(t, open(), "refresh", "new synthetic refresh")
		})
	}
}

func seedLegacyFile(t *testing.T, path string, empty bool) {
	t.Helper()
	raw, err := os.ReadFile("testdata/v1.26.0.enc")
	if err != nil {
		t.Fatal(err)
	}
	if empty {
		var data encFile
		if err := json.Unmarshal(raw, &data); err != nil {
			t.Fatal(err)
		}
		data.Items = map[string]encItem{}
		data.Iter = 100_000 // The lowest accepted cost: this file holds nothing of its old key.
		raw, err = json.Marshal(data)
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
}
