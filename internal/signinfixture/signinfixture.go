// Package signinfixture stores a sign-in for a test, as `runos login` does. Test support only.
package signinfixture

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/runos-official/cli/internal/auth"
	"github.com/runos-official/cli/internal/config"
	"github.com/runos-official/cli/internal/credentialfixture"
	"github.com/runos-official/cli/internal/roidauth"
	"github.com/runos-official/cli/internal/securestore"
)

// PrepareStore puts an empty credential file in the config folder and returns its path.
func PrepareStore(t testing.TB) string {
	t.Helper()
	dir, err := config.Dir()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "roid-credentials.enc")
	credentialfixture.Prepare(t, path)
	return path
}

// StorePair stores a proof key and a refresh token for a person at an issuer, and returns the path of
// the credential file. The test sets HOME and auth.PassphraseEnvVar before.
func StorePair(t testing.TB, issuer, person, refresh string) string {
	t.Helper()
	dir, err := config.Dir()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "roid-credentials.enc")
	passphrase := os.Getenv(auth.PassphraseEnvVar)
	if _, err := os.Stat(path); err == nil {
		store, err := securestore.NewEncryptedFile(path, []byte(passphrase))
		if err != nil {
			t.Fatal(err)
		}
		setPair(t, store, issuer, person, refresh)
		return path
	}
	raw := templates.build(t, passphrase, func(store securestore.Store) { setPair(t, store, issuer, person, refresh) })
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// RefreshToken returns the stored refresh token of a person at an issuer. The test sets HOME and
// auth.PassphraseEnvVar before.
func RefreshToken(t testing.TB, issuer, person string) string {
	t.Helper()
	dir, err := config.Dir()
	if err != nil {
		t.Fatal(err)
	}
	store, err := securestore.NewEncryptedFile(filepath.Join(dir, "roid-credentials.enc"), []byte(os.Getenv(auth.PassphraseEnvVar)))
	if err != nil {
		t.Fatal(err)
	}
	token, err := store.Get(itemBase(issuer, person) + ".refresh")
	if err != nil {
		t.Fatal(err)
	}
	return string(token)
}

// itemBase is the start of the item names of roidauth: a hash of the issuer, then the person.
func itemBase(issuer, person string) string {
	hash := sha256.Sum256([]byte(issuer))
	return hex.EncodeToString(hash[:6]) + "." + person
}

// templates builds credential files with one key for each passphrase. The key of a credential file
// is slow to derive on purpose, and with race detection it costs a second or more. The store of the
// CLI writes these files and derives the key again when a command opens one: only the fixture reuses it.
var templates = templateStores{open: map[string]*templateStore{}}

type templateStores struct {
	mu   sync.Mutex
	open map[string]*templateStore
}

type templateStore struct {
	dir   string
	empty []byte
	store securestore.Store
}

const templateFile = "credentials.enc"

// build returns the bytes of a new credential file after fill. It leaves nothing on the disk.
func (s *templateStores) build(t testing.TB, passphrase string, fill func(securestore.Store)) []byte {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	template := s.open[passphrase]
	if template == nil {
		dir, err := os.MkdirTemp("", "signinfixture-")
		if err != nil {
			t.Fatal(err)
		}
		template = &templateStore{dir: dir}
		defer func() { _ = os.RemoveAll(dir) }()
		path := filepath.Join(dir, templateFile)
		credentialfixture.Prepare(t, path)
		if template.store, err = securestore.NewEncryptedFile(path, []byte(passphrase)); err != nil {
			t.Fatal(err)
		}
		if template.empty, err = os.ReadFile(path); err != nil {
			t.Fatal(err)
		}
		s.open[passphrase] = template
	} else {
		if err := os.Mkdir(template.dir, 0o700); err != nil {
			t.Fatal(err)
		}
		defer func() { _ = os.RemoveAll(template.dir) }()
		if err := os.WriteFile(filepath.Join(template.dir, templateFile), template.empty, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	fill(template.store)
	raw, err := os.ReadFile(filepath.Join(template.dir, templateFile))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// setPair stores the pair under the item names of roidauth.
func setPair(t testing.TB, store securestore.Store, issuer, person, refresh string) {
	t.Helper()
	key, err := roidauth.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	base := itemBase(issuer, person)
	if err := store.Set(base+".key", key.Seed()); err != nil {
		t.Fatal(err)
	}
	if err := store.Set(base+".refresh", []byte(refresh)); err != nil {
		t.Fatal(err)
	}
}
