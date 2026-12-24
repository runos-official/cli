package releasecheck

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A release that is cut by hand is not in the release registry, and the installer refuses a
// version that is not there. The last lines of the script are the only place where the person
// who cut the release can learn it. The script needs gh and a remote before it gets there, so
// the test runs its last part alone, with a gh that answers nothing.
func TestReleaseSaysThatTheInstallerWaitsForTheRegistration(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash is not installed")
	}
	raw, err := os.ReadFile(filepath.Join("..", "..", "scripts", "release.sh"))
	if err != nil {
		t.Fatal(err)
	}
	script := string(raw)
	if strings.Contains(script, "Templates R2") {
		t.Error("the script still names the retired Templates service")
	}
	_, end, found := strings.Cut(script, "\n# Done\n")
	if !found {
		t.Fatal("the script has no Done part")
	}
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	helpers := "set -euo pipefail\nGREEN='' GRAY='' YELLOW='' NC=''\nwarn() { printf '%s\\n' \"$1\"; }\n" +
		"VERSION=v9.8.7 INTEGRATION_BRANCH=dev RELEASE_SHA=0000000 RECORD_BRANCH=main NWO=example/cli\n"
	cmd := exec.Command("bash", "-c", helpers+end)
	cmd.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("the last part of the script failed: %v\n%s", err, out)
	}
	for _, want := range []string{
		"The installer refuses v9.8.7 until its digests are in the release registry",
		"npm run cli-registry -- register v9.8.7",
	} {
		if !strings.Contains(string(out), want) {
			t.Errorf("the last lines do not say %q:\n%s", want, out)
		}
	}
}
