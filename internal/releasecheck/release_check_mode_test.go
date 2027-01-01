package releasecheck

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// stubbedRelease is a scratch git repository that holds a copy of the release scripts.
// Stub go, make, python3 and gh programs come first on PATH, and each stub appends
// one line to a log. The real `go test` never runs, so the test cannot recurse into
// itself, and nothing reaches the network.
type stubbedRelease struct {
	dir, log, home string
	env            []string
}

const stubLogLine = `printf '%s %s\n' "$(basename "$0")" "$*" >> "$STUB_LOG"`

var releaseStubs = map[string]string{
	// `go env` answers with a made-up path. `go telemetry` writes down whose setting it changes. Neither is a gate.
	// `go test` writes down its environment.
	"go": `if [ "$1" = env ]; then echo "/stub/$2"; exit; fi` + "\n" +
		`if [ "$1" = telemetry ]; then echo "$2 ${XDG_CONFIG_HOME:-$HOME}" >> "$STUB_LOG.telemetry"; exit; fi` + "\n" + stubLogLine + "\n" +
		`if [ "$1" = test ]; then { env; echo "umask=$(umask)"; } > "$STUB_LOG.env"; if [ -n "$STUB_FAIL_GO_TEST" ]; then exit 1; fi; fi`,
	"make":    stubLogLine,
	"python3": stubLogLine + "\necho 'stub: clean'",
	// gh is present, but its sign-in check fails: the release preflight must refuse.
	"gh": stubLogLine + "\n" + `if [ "$1 $2" = "auth status" ]; then exit 1; fi`,
}

func newStubbedRelease(t *testing.T, failGoTest bool) *stubbedRelease {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash is not installed")
	}
	root := t.TempDir()
	s := &stubbedRelease{
		dir:  filepath.Join(root, "repo"),
		log:  filepath.Join(root, "calls.log"),
		home: filepath.Join(root, "home"),
	}
	bin := filepath.Join(root, "bin")
	tmp := filepath.Join(root, "tmp")
	for _, d := range []string{filepath.Join(s.dir, "scripts"), bin, s.home, tmp} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"release.sh", "record_ref.sh", "go_test.sh", "go_test_race.sh"} {
		raw, err := os.ReadFile(filepath.Join("..", "..", "scripts", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(s.dir, "scripts", name), raw, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// No work of git in the background, which would write into the folder while the test removes it.
	if err := os.WriteFile(filepath.Join(s.home, ".gitconfig"), []byte("[maintenance]\n\tauto = false\n[gc]\n\tauto = 0\n[receive]\n\tautogc = false\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, body := range releaseStubs {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, k := range os.Environ() {
		if !strings.HasPrefix(k, "RUNOS_RELEASE_") && !strings.HasPrefix(k, "GIT_") &&
			!strings.HasPrefix(k, "PATH=") && !strings.HasPrefix(k, "HOME=") && !strings.HasPrefix(k, "TMPDIR=") {
			s.env = append(s.env, k)
		}
	}
	s.env = append(s.env, "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"),
		"HOME="+s.home, "TMPDIR="+tmp, "STUB_LOG="+s.log, "GIT_CONFIG_NOSYSTEM=1")
	if failGoTest {
		s.env = append(s.env, "STUB_FAIL_GO_TEST=1")
	}
	s.git(t, "init", "--quiet", "--initial-branch=dev")
	s.git(t, "add", "-A")
	s.git(t, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false",
		"commit", "--quiet", "-m", "scratch")
	return s
}

func (s *stubbedRelease) git(t *testing.T, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir, cmd.Env = s.dir, s.env
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// run runs one of the copied scripts with extra environment, and returns its output.
func (s *stubbedRelease) run(script string, extraEnv []string, args ...string) (string, error) {
	cmd := exec.Command("bash", append([]string{filepath.Join("scripts", script)}, args...)...)
	cmd.Dir, cmd.Env = s.dir, append(append([]string{}, s.env...), extraEnv...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// calls names every stub call in order: a code gate by its gate name, else its argv.
func (s *stubbedRelease) calls(t *testing.T) []string {
	t.Helper()
	raw, err := os.ReadFile(s.log)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		switch {
		case strings.HasPrefix(line, "python3 ") && strings.HasSuffix(line, "/scripts/leakcheck.py"):
			names = append(names, "leak gate")
		case strings.HasPrefix(line, "python3 ") && strings.HasSuffix(line, "/scripts/unscannable_check.py"):
			names = append(names, "scannability gate")
		case line == "go build ./...", line == "go vet ./...", line == "go test ./...":
			names = append(names, line)
		case strings.HasPrefix(line, "make local LOCAL_BIN_DIR="):
			names = append(names, "make local")
		default:
			names = append(names, line)
		}
	}
	return names
}

func (s *stubbedRelease) makeLocalBinDir(t *testing.T) string {
	t.Helper()
	raw, _ := os.ReadFile(s.log)
	for _, line := range strings.Split(string(raw), "\n") {
		if dir, ok := strings.CutPrefix(line, "make local LOCAL_BIN_DIR="); ok {
			return dir
		}
	}
	return ""
}

var codeGateOrder = []string{"leak gate", "scannability gate", "go build ./...", "go vet ./...", "go test ./...", "make local"}

// The objective baseline runs the Gate chain step with no version. With --check that
// must run the code gates only, in the release order, on the checked-out commit,
// whatever the branch variables hold, and must never tag or reach GitHub.
func TestReleaseCheckWithoutVersionRunsTheCodeGatesOnly(t *testing.T) {
	rows := []struct {
		name string
		env  []string
		args []string
	}{
		{"empty branch values", []string{"RUNOS_RELEASE_INTEGRATION_BRANCH=", "RUNOS_RELEASE_RECORD_BRANCH="}, []string{"", "--check"}},
		{"dev target values", []string{"RUNOS_RELEASE_INTEGRATION_BRANCH=dev", "RUNOS_RELEASE_RECORD_BRANCH=deployed"}, []string{"", "--check"}},
		{"objective target values", []string{"RUNOS_RELEASE_INTEGRATION_BRANCH=fm/obj-112-one-deploy", "RUNOS_RELEASE_RECORD_BRANCH=deployed-rc/obj-112"}, []string{"", "--check"}},
		{"no branch variables, --check alone", nil, []string{"--check"}},
		{"no branch variables, --check then empty version", nil, []string{"--check", ""}},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			s := newStubbedRelease(t, false)
			s.git(t, "checkout", "--quiet", "--detach")
			head := s.git(t, "rev-parse", "HEAD")
			out, err := s.run("release.sh", row.env, row.args...)
			if err != nil {
				t.Fatalf("release.sh %q: %v\n%s", row.args, err, out)
			}
			if got := s.calls(t); strings.Join(got, "|") != strings.Join(codeGateOrder, "|") {
				t.Fatalf("calls are %q, want the code gates in order %q\n%s", got, codeGateOrder, out)
			}
			binDir := s.makeLocalBinDir(t)
			if binDir == "" || strings.HasPrefix(binDir, s.home) {
				t.Errorf("make local must install into a scratch directory outside HOME, got %q", binDir)
			}
			for _, want := range []string{"release preflight", "sensitivity scan", "not a release check"} {
				if !strings.Contains(out, want) {
					t.Errorf("output must say %q, got:\n%s", want, out)
				}
			}
			if got := s.git(t, "rev-parse", "HEAD"); got != head {
				t.Errorf("HEAD moved from %s to %s", head, got)
			}
			if tags := s.git(t, "tag"); tags != "" {
				t.Errorf("a check must create no tag, found %q", tags)
			}
		})
	}
}

func TestReleaseCheckWithoutVersionFailsOnAFailingGate(t *testing.T) {
	s := newStubbedRelease(t, true)
	out, err := s.run("release.sh", nil, "", "--check")
	if err == nil {
		t.Fatalf("a failing go test must fail the check, got exit 0:\n%s", out)
	}
	want := codeGateOrder[:5]
	if got := s.calls(t); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("calls are %q, want %q (stop at the failing gate)", got, want)
	}
}

// Every row must end in a refusal before any code gate runs. A row that names a
// version must reach the versioned path: the stub gh refuses its sign-in check, so
// "gh is not authenticated" proves the preflight ran. No argument may be dropped or
// ignored: a dropped one turns a release run into a code-gates-only exit 0, and an
// ignored typo of --check turns a check into a real release.
func TestReleaseRefusalsThatTheCodeGatesModeKeeps(t *testing.T) {
	rows := []struct {
		name, script, wantOut string
		args                  []string
	}{
		{"empty version without --check", "release.sh", "usage:", []string{""}},
		{"no arguments", "release.sh", "usage:", nil},
		{"malformed version with --check", "release.sh", "VERSION must look like", []string{"1.2", "--check"}},
		{"malformed version after --check", "release.sh", "VERSION must look like", []string{"--check", "not-a-version"}},
		{"versioned check refuses at the preflight", "release.sh", "gh is not authenticated", []string{"v9.9.9-rc.1", "--check"}},
		{"version after --check takes the versioned path", "release.sh", "gh is not authenticated", []string{"--check", "v9.9.9-rc.1"}},
		{"versioned release reaches the preflight", "release.sh", "gh is not authenticated", []string{"v9.9.9-rc.1"}},
		{"misspelt --check is not ignored", "release.sh", "usage:", []string{"v9.9.9-rc.1", "--chek"}},
		{"extra argument after a versioned check", "release.sh", "usage:", []string{"v9.9.9-rc.1", "--check", "extra"}},
		{"extra argument after a no-version check", "release.sh", "usage:", []string{"", "--check", "extra"}},
		{"two versions", "release.sh", "usage:", []string{"v9.9.9-rc.1", "v9.9.9-rc.2"}},
		{"final-check refuses an empty version", "record_ref.sh", "must look like", []string{"final-check", "", "dev", "dev", "deployed"}},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			s := newStubbedRelease(t, false)
			out, err := s.run(row.script, nil, row.args...)
			if err == nil {
				t.Fatalf("%s %q must refuse, got exit 0:\n%s", row.script, row.args, out)
			}
			if !strings.Contains(out, row.wantOut) {
				t.Errorf("output must contain %q, got:\n%s", row.wantOut, out)
			}
			for _, c := range s.calls(t) {
				if c != "gh auth status" {
					t.Errorf("no code gate may run before the refusal, got call %q", c)
				}
			}
			if tags := s.git(t, "tag"); tags != "" {
				t.Errorf("a refusal must create no tag, found %q", tags)
			}
		})
	}
}
