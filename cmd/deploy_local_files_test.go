package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/runos-official/cli/internal/deploy"
)

// The dry-run store refuses exactly the writes the disk refuses, writes
// nothing to disk, and serves its writes back (finding 1862).
func TestMemoryFilesWriteLikeTheDisk(t *testing.T) {
	dir := t.TempDir()
	existing := filepath.Join(dir, "vars.env")
	if err := os.WriteFile(existing, []byte("A=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	notADir := filepath.Join(dir, "plain")
	if err := os.WriteFile(notADir, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}

	rows := []struct {
		name    string
		path    string
		wantErr bool
	}{
		{"new file in an existing directory", filepath.Join(dir, "new.env"), false},
		{"existing file", existing, false},
		{"missing parent directory", filepath.Join(dir, "defaults", "vars.env"), true},
		{"parent is a file", filepath.Join(notADir, "vars.env"), true},
		{"path is a directory", filepath.Join(dir, "sub"), true},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			mem := memoryFiles()
			err := mem.saveEnv(row.path, map[string]string{"B": "2"})
			if (err != nil) != row.wantErr {
				t.Fatalf("memory saveEnv err = %v, wantErr %v", err, row.wantErr)
			}
			if row.wantErr {
				if _, held := mem.memory[row.path]; held {
					t.Errorf("a refused write is held in memory")
				}
				return
			}
			got, err := mem.loadEnv(row.path)
			if err != nil || got["B"] != "2" || len(got) != 1 {
				t.Errorf("loadEnv = %v, %v; want the written map", got, err)
			}
			if b, _ := os.ReadFile(existing); string(b) != "A=1\n" {
				t.Errorf("the memory store changed a file on disk: %q", b)
			}
			if _, err := os.Stat(filepath.Join(dir, "new.env")); !os.IsNotExist(err) {
				t.Errorf("the memory store created a file on disk")
			}
		})
	}

	// The same paths through the disk give the same outcome.
	for _, row := range rows {
		target := row.path
		if !row.wantErr {
			target = filepath.Join(t.TempDir(), filepath.Base(row.path))
		}
		err := deploy.SaveEnvFile(target, map[string]string{"B": "2"})
		if (err != nil) != row.wantErr {
			t.Errorf("%s: disk SaveEnvFile err = %v, wantErr %v", row.name, err, row.wantErr)
		}
	}
}
