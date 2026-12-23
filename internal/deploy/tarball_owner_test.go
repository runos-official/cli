package deploy

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

// FCR 2945: the archive leaves the machine, so it must not record who owns
// the files on it. The cluster agent does not read these fields.
func TestTarballRecordsNoLocalOwner(t *testing.T) {
	if os.Getuid() == 0 {
		t.Log("root has the ids 0 and 0, so only the names prove something here")
	}
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "src", "run.sh"), []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	archive, err := CreateTarball(dir)
	if err != nil {
		t.Fatal(err)
	}
	gz, err := gzip.NewReader(archive)
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for r := tar.NewReader(gz); ; seen++ {
		h, err := r.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if h.Uname != "" || h.Gname != "" || h.Uid != 0 || h.Gid != 0 {
			t.Errorf("%s records the owner %q:%q (%d:%d)", h.Name, h.Uname, h.Gname, h.Uid, h.Gid)
		}
		if h.Name == "src/run.sh" && h.Mode&0o777 != 0o755 {
			t.Errorf("mode of %s = %o, want 755", h.Name, h.Mode&0o777)
		}
	}
	if seen == 0 {
		t.Fatal("the archive is empty")
	}
}
