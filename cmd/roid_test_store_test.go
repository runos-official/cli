package cmd

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"github.com/runos-official/cli/internal/auth"
	"github.com/runos-official/cli/internal/config"
	"github.com/runos-official/cli/internal/credentialfixture"
	"github.com/runos-official/cli/internal/roidauth"
	"github.com/runos-official/cli/internal/securestore"
)

// prepareRoidStore makes the encrypted credential file of the current config cheap to open.
func prepareRoidStore(t *testing.T) {
	t.Helper()
	dir, err := config.Dir()
	if err != nil {
		t.Fatal(err)
	}
	credentialfixture.Prepare(t, filepath.Join(dir, "roid-credentials.enc"))
}

func storeRoidTestPair(t *testing.T, issuer, person, refresh string) string {
	t.Helper()
	dir, err := config.Dir()
	if err != nil {
		t.Fatal(err)
	}
	prepareRoidStore(t)
	path := filepath.Join(dir, "roid-credentials.enc")
	store, err := securestore.NewEncryptedFile(path, []byte(os.Getenv(auth.PassphraseEnvVar)))
	if err != nil {
		t.Fatal(err)
	}
	key, err := roidauth.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256([]byte(issuer))
	base := hex.EncodeToString(hash[:6]) + "." + person
	if err := store.Set(base+".key", key.Seed()); err != nil {
		t.Fatal(err)
	}
	if err := store.Set(base+".refresh", []byte(refresh)); err != nil {
		t.Fatal(err)
	}
	return path
}
