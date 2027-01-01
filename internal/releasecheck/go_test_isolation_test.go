package releasecheck

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The release gate runs the suite on the machine of a person. The tests must not see that person's
// home folder, RUNOS_ variables, KUBECONFIG or umask, and Go must still find its caches.
func TestTheReleaseGateHidesThePersonFromTheTests(t *testing.T) {
	s := newStubbedRelease(t, false)
	// The shell of this person makes every new file private.
	if err := os.WriteFile(filepath.Join(s.home, "shell.sh"), []byte("umask 077\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	personal := []string{"RUNOS_API_KEY=synthetic-key", "RUNOS_CONFIG_DIR=/personal/.runos", "RUNOS_TEST_KEYCHAIN=1", "KUBECONFIG=/personal/.kube/config",
		"XDG_CONFIG_HOME=/personal/.config",
		"BASH_ENV=" + filepath.Join(s.home, "shell.sh")}
	if out, err := s.run("release.sh", personal, "", "--check"); err != nil {
		t.Fatalf("release.sh: %v\n%s", err, out)
	}
	raw, err := os.ReadFile(s.log + ".env")
	if err != nil {
		t.Fatal(err)
	}
	env := map[string]string{}
	for _, line := range strings.Split(string(raw), "\n") {
		if name, value, ok := strings.Cut(line, "="); ok {
			env[name] = value
			if strings.HasPrefix(name, "RUNOS_") || name == "KUBECONFIG" || name == "XDG_CONFIG_HOME" {
				t.Errorf("go test got the variable %s of the caller", name)
			}
		}
	}
	home, temp := env["HOME"], env["TMPDIR"]
	if home == "" || home == s.home {
		t.Errorf("go test got the home folder of the caller: %q", home)
	}
	// Beside the temp folder: inside it, the guard for a forgotten HOME would accept this home.
	if temp == "" || strings.HasPrefix(home, temp) || filepath.Dir(home) != filepath.Dir(temp) {
		t.Errorf("HOME=%q must lie beside TMPDIR=%q", home, temp)
	}
	if _, err := os.Stat(home); !os.IsNotExist(err) {
		t.Errorf("the home folder of the tests is still there: %v", err)
	}
	// Without this Go leaves a process behind that writes into the home while the script removes it.
	if raw, _ := os.ReadFile(s.log + ".telemetry"); string(raw) != "off "+home+"\n" {
		t.Errorf("the telemetry of Go for the home folder of the tests: %q, want off", raw)
	}
	if env["umask"] != "0022" {
		t.Errorf("go test got the umask %q, want 0022", env["umask"])
	}
	for _, name := range []string{"GOENV", "GOPATH", "GOCACHE", "GOMODCACHE"} {
		if env[name] != "/stub/"+name {
			t.Errorf("%s = %q, want the one of the caller", name, env[name])
		}
	}
}

// Whatever runs the suite on a person's machine goes through scripts/go_test.sh. `go test -c` only builds.
func TestNoScriptRunsTheSuiteWithThePersonInReach(t *testing.T) {
	bare := regexp.MustCompile(`(?m)^[^#\n]*\bgo test +(\./|-[^c]|")`)
	for _, name := range []string{"Makefile", "scripts/release.sh", "scripts/hotfix_check.sh", "scripts/go_test_race.sh"} {
		raw, err := os.ReadFile(filepath.Join("..", "..", name))
		if err != nil {
			t.Fatal(err)
		}
		if line := bare.Find(raw); line != nil {
			t.Errorf("%s runs go test by itself: %q", name, line)
		}
		if !strings.Contains(string(raw), "scripts/go_test.sh") {
			t.Errorf("%s does not run the suite through scripts/go_test.sh", name)
		}
	}
}
