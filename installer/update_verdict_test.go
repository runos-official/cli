package installer

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/update"
)

// askUpdater gives the answer of the gh of this world to the check of `runos update`.
func (w world) askUpdater(t *testing.T) (string, error) {
	t.Helper()
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash is not installed")
	}
	cat, err := exec.LookPath("cat")
	if err != nil {
		t.Skip("cat is not installed")
	}
	dir := t.TempDir()
	if err := os.Symlink(cat, filepath.Join(dir, "cat")); err != nil {
		t.Skip("no symlinks here")
	}
	files := map[string]string{"gh.out": w.ghOutput}
	if !w.noGh {
		files["gh"] = "#!" + bash + "\n" + ghStandIn + "\n"
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	oldGh := ""
	if w.oldGh {
		oldGh = "1"
	}
	for name, value := range map[string]string{"PATH": dir, "WORK": dir, "GH_EXIT": w.ghExit, "GH_HOST": "ghe.example.com", "BROKEN_GH": w.brokenGh, "OLD_GH": oldGh} {
		t.Setenv(name, value)
	}
	var said bytes.Buffer
	err = update.VerifySignature(filepath.Join(dir, "runos.tar.gz"), "1.22.3", &said)
	return said.String(), err
}

// FCR 3919: `runos update` judges an answer of gh as the installers do, by the same table.
func TestTheUpdaterJudgesTheSignatureAsTheInstallersDo(t *testing.T) {
	for name, w := range noYes() {
		t.Run("stops: "+name, func(t *testing.T) {
			if said, err := w.askUpdater(t); err == nil || !strings.Contains(err.Error(), "did not confirm that RunOS signed v1.22.3") {
				t.Errorf("err = %v, want a stop\n%.600s", err, said)
			}
		})
	}
	for name, w := range notRun {
		t.Run("goes on: "+name, func(t *testing.T) {
			if said, err := w.askUpdater(t); err != nil || !strings.Contains(said, "Warning: the signature of the release was not checked") {
				t.Errorf("err = %v, want a warning\n%s", err, said)
			}
		})
	}
	if said, err := (world{ghExit: "0", ghOutput: verified}).askUpdater(t); err != nil || !strings.Contains(said, "Verified the build signature") {
		t.Errorf("a valid signature: %v\n%s", err, said)
	}
}
