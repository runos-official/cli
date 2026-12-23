package releasecheck

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// FCR 2895: `make release VERSION=--check` reached release.sh as its check option with no version.
// It ran the code gates and exited 0. Only a version may pass the make target.
func TestMakeReleaseRefusesAValueThatIsNotAVersion(t *testing.T) {
	if _, err := exec.LookPath("make"); err != nil {
		t.Skip("make is not installed")
	}
	makefile, err := os.ReadFile(filepath.Join("..", "..", "Makefile"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ version, check, want string }{
		{"--check", "", ""},
		{"1.7.0", "", ""},
		{"", "", ""},
		{"v1.7", "", ""},
		{"v1.7.0 --check", "", ""},
		{"v1.7.0", "", "v1.7.0"},
		{"v1.7.0-rc.2", "1", "v1.7.0-rc.2 --check"},
	} {
		t.Run(tc.version+"/"+tc.check, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.Mkdir(filepath.Join(dir, "scripts"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "Makefile"), makefile, 0o644); err != nil {
				t.Fatal(err)
			}
			stub := "#!/bin/sh\nprintf '%s\\n' \"$*\" > called\n"
			if err := os.WriteFile(filepath.Join(dir, "scripts", "release.sh"), []byte(stub), 0o755); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command("make", "release", "VERSION="+tc.version, "CHECK="+tc.check)
			cmd.Dir = dir
			out, err := cmd.CombinedOutput()
			called, _ := os.ReadFile(filepath.Join(dir, "called"))
			if got := strings.TrimSpace(string(called)); got != tc.want {
				t.Errorf("release.sh got %q, want %q\n%s", got, tc.want, out)
			}
			if (err == nil) != (tc.want != "") {
				t.Errorf("err = %v\n%s", err, out)
			}
			if tc.want == "" && !strings.Contains(string(out), "VERSION=v1.7.0") {
				t.Errorf("the refusal does not show a right call:\n%s", out)
			}
		})
	}
}
