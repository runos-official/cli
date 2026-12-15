package config

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

/*
FCR 1576. Save wrote config.json in place with os.WriteFile, so an interrupted write left a
truncated file that holds the sign-in. Save must replace the file in one step: a reader sees the
old file or the new one, never a partial one.
*/

// saveTestDir points the config directory at a fresh temp directory and returns the file path.
func saveTestDir(t *testing.T) (dir, path string) {
	t.Helper()
	dir = filepath.Join(t.TempDir(), ".runos")
	t.Setenv("RUNOS_CONFIG_DIR", dir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	return dir, filepath.Join(dir, configFileName)
}

// An in-place write changes the bytes under every open handle. A replace leaves the old file
// whole for a reader that still holds it, which a hard link to the old file shows.
func TestSaveReplacesTheFileInsteadOfWritingInPlace(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("hard links and rename semantics differ on windows")
	}
	dir, path := saveTestDir(t)
	old := []byte(`{"account_id":"old"}`)
	if err := os.WriteFile(path, old, 0o600); err != nil {
		t.Fatal(err)
	}
	held := filepath.Join(dir, "held-by-a-reader")
	if err := os.Link(path, held); err != nil {
		t.Fatal(err)
	}

	if err := (&Config{AccountID: "new"}).Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}

	got, err := os.ReadFile(held)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(old) {
		t.Errorf("Save wrote into the existing file; a reader holding it saw %q", got)
	}
	loaded, err := Load()
	if err != nil {
		t.Fatalf("Load after Save: %v", err)
	}
	if loaded.AccountID != "new" {
		t.Errorf("account_id = %q, want new", loaded.AccountID)
	}
}

// A write that fails must leave the old config whole and leave no temp file behind.
func TestSaveThatFailsLeavesTheOldFileIntact(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a directory the test user cannot write")
	}
	dir, path := saveTestDir(t)
	old := []byte(`{"account_id":"old"}`)
	if err := os.WriteFile(path, old, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })

	if err := (&Config{AccountID: "new"}).Save(); err == nil {
		t.Error("Save into a read-only directory must fail, not write the file in place")
	}

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(old) {
		t.Errorf("old config changed after a failed Save: %q", got)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Errorf("a failed Save left extra files: %v", entries)
	}
}

// The file holds credentials, so it ends 0600 even when it existed with a looser mode.
func TestSaveKeepsTheFileOwnerOnly(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix file modes")
	}
	_, path := saveTestDir(t)
	if err := os.WriteFile(path, []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}

	if err := (&Config{AccountID: "new"}).Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Errorf("config.json mode = %o, want 600", mode)
	}
}

func TestCompleteRoidRetirementKeepsNewerConfig(t *testing.T) {
	for _, replaceSignIn := range []bool{false, true} {
		name := "same retired sign-in"
		if replaceSignIn {
			name = "new sign-in with matching identity and timestamp"
		}
		t.Run(name, func(t *testing.T) {
			saveTestDir(t)
			const issuer, person, when = "https://identity.example.com", "p_example", "2026-01-01T00:00:00Z"
			pending := &Config{Roid: &RoidSignIn{Issuer: issuer, PersonID: person, SignedInAt: when}}
			if err := pending.Save(); err != nil {
				t.Fatal(err)
			}
			newer, err := LoadLocal()
			if err != nil {
				t.Fatal(err)
			}
			if replaceSignIn {
				newer.ApplyRoidLogin(issuer, person, "abcde", when)
			}
			newer.DefaultClusterID = "example-cluster"
			if err := newer.Save(); err != nil {
				t.Fatal(err)
			}

			if err := pending.CompleteRoidRetirement(context.Background(), func() error { return nil }); err != nil {
				t.Fatal(err)
			}
			saved, err := LoadLocal()
			if err != nil {
				t.Fatal(err)
			}
			for _, got := range []*Config{saved, pending} {
				if got.DefaultClusterID != newer.DefaultClusterID || got.AccountID != newer.AccountID {
					t.Fatal("conditional cleanup discarded a newer config setting")
				}
				if (got.Roid != nil) != replaceSignIn {
					t.Fatalf("Roid record presence = %v, want %v", got.Roid != nil, replaceSignIn)
				}
			}
		})
	}
}

func TestDefaultInitializationPreservesPublishedSignIn(t *testing.T) {
	saveTestDir(t)
	catalog := filepath.Join(t.TempDir(), "environments.json")
	const remote = `{"default":"prod","environments":{"prod":{"domains":{"console":"https://console.example.com","api":"https://api.example.com"}}}}`
	if err := os.WriteFile(catalog, []byte(remote), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("RUNOS_ENVIRONMENTS_FILE", catalog)
	const issuer = "https://identity.example.com"
	published := &Config{AuthIssuer: issuer}
	published.ApplyRoidLogin(issuer, "p_example", "acct-example", "2026-01-01T00:00:00Z")
	if err := published.Save(); err != nil {
		t.Fatal(err)
	}
	// A first-run command can have already observed a missing file before publication.
	if _, err := InitFromRemote(); err != nil {
		t.Fatal(err)
	}
	got, err := LoadLocal()
	if err != nil {
		t.Fatal(err)
	}
	if !got.HasRoidSignIn() || !published.MatchesRoidSignIn(got) || got.AccountID != published.AccountID {
		t.Fatal("initialization replaced the authority of the sign-in already on disk")
	}
}
