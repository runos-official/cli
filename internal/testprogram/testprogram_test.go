package testprogram

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/runos-official/cli/internal/config"
)

// machine is a made-up machine: a home folder that a test must not reach, and a temp folder beside it.
// Nothing here uses the real home, so the tests do no harm when a guard is broken.
type machine struct {
	home, temp string
	api        *httptest.Server
	hits       atomic.Int32
}

func newMachine(t *testing.T) *machine {
	t.Helper()
	root := t.TempDir()
	m := &machine{home: filepath.Join(root, "home"), temp: filepath.Join(root, "temp")}
	m.api = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m.hits.Add(1)
		http.NotFound(w, r)
	}))
	t.Cleanup(m.api.Close)
	for _, dir := range []string{m.temp, filepath.Join(m.home, ".runos")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	content := `{"account_id":"acct-marker","api_key":"synthetic-key","conductor_url":"` + m.api.URL + `"}`
	if err := os.WriteFile(filepath.Join(m.home, ".runos", "config.json"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return m
}

func build(t *testing.T, command *exec.Cmd) {
	t.Helper()
	if out, err := command.CombinedOutput(); err != nil {
		t.Fatalf("%v: %v\n%s", command.Args, err, out)
	}
}

// run starts the program with this environment only. The PATH is empty, so it finds no keychain tool.
func (m *machine) run(t *testing.T, program string, env []string, args ...string) (string, bool) {
	t.Helper()
	command := exec.Command(program, args...)
	command.Env = append([]string{"PATH=" + t.TempDir()}, env...)
	out, err := command.CombinedOutput()
	return string(out), err == nil
}

// signedInHome is a temp home whose config names a person of the identity service.
func (m *machine) signedInHome(t *testing.T) string {
	t.Helper()
	home := filepath.Join(m.temp, "home")
	t.Setenv("RUNOS_CONFIG_DIR", filepath.Join(home, ".runos"))
	cfg := &config.Config{AuthIssuer: m.api.URL}
	cfg.ApplyEnvironment("prod", m.api.URL, m.api.URL)
	cfg.ApplyRoidLogin(m.api.URL, "p_synthetic", "acct-synthetic", "2026-01-01T00:00:00Z")
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	return home
}

func TestTheProgramOfATestNeverReachesTheMachine(t *testing.T) {
	m := newMachine(t)
	program := filepath.Join(t.TempDir(), "runos")
	build(t, buildCommand(program, m.temp))
	signedIn := m.signedInHome(t)
	before := files(t, m.home)

	for _, tc := range []struct {
		name string
		env  []string
		args []string
		want string
	}{
		{"home folder", []string{"HOME=" + m.home}, []string{"config", "get"}, "is not a temp directory"},
		{"config folder", []string{"HOME=" + signedIn, "RUNOS_CONFIG_DIR=" + filepath.Join(m.home, ".runos")},
			[]string{"config", "get"}, "must be under the temp directory"},
		{"credential store", []string{"HOME=" + signedIn}, []string{"whoami"}, "the real OS credential store is off limits"},
		// `vpn status` only asks, so it changes no tunnel even without the guard.
		{"VPN service", []string{"HOME=" + signedIn}, []string{"vpn", "status"}, "no-daemon-in-tests.sock"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, ok := m.run(t, program, tc.env, tc.args...)
			if ok || !strings.Contains(out, tc.want) {
				t.Errorf("runos %s succeeded: %v, want a refusal with %q:\n%s", strings.Join(tc.args, " "), ok, tc.want, out)
			}
			if strings.Contains(out, "acct-marker") {
				t.Errorf("the program read the home folder of the machine:\n%s", out)
			}
		})
	}
	if got := m.hits.Load(); got != 0 {
		t.Errorf("the program sent %d requests, want none", got)
	}
	if after := files(t, m.home); after != before {
		t.Errorf("the home folder of the machine changed\n--- before ---\n%s\n--- after ---\n%s", before, after)
	}
}

/*
A test that sets its own HOME must not move the caches of Go with it.

Without GOMODCACHE in the environment Go derives it from HOME. The build then downloaded every module
into the temp home of the test. Go makes those folders read-only, so the cleanup of the test failed.
It showed only when that test was the first one to build the program, as in the public CI.
*/
func TestABuildKeepsTheCachesOfTheMachine(t *testing.T) {
	names := []string{"GOMODCACHE", "GOCACHE", "GOPATH", "GOENV"}
	ask := func(env []string) string {
		command := exec.Command("go", append([]string{"env"}, names...)...)
		command.Env = env
		out, err := command.CombinedOutput()
		if err != nil {
			t.Fatalf("go env: %v\n%s", err, out)
		}
		return string(out)
	}
	want := ask(nil)

	home := t.TempDir()
	for _, name := range []string{"HOME", "USERPROFILE", "LocalAppData", "AppData"} {
		t.Setenv(name, home)
	}
	for _, name := range names {
		t.Setenv(name, "") // as on a machine that sets none of them
	}
	if got := ask(BuildCommand(filepath.Join(home, "runos")).Env); got != want {
		t.Errorf("a build under another HOME uses\n%s\nwant the caches of the machine\n%s", got, want)
	}
}

/*
No Go command may run under the HOME of a test.

A Go command that finds no telemetry folder under its HOME makes one and starts a process that goes on
after the command. That process wrote into the temp home of a test while the cleanup removed it. A test
binary that starts itself again with another HOME must not do it either, so nothing here runs Go early.
*/
func TestNoGoCommandRunsUnderTheHomeOfATest(t *testing.T) {
	for _, tc := range []struct {
		name    string
		command func() *exec.Cmd
	}{
		{"the start of a test binary", func() *exec.Cmd { return exec.Command(os.Args[0], "-test.run=^$") }},
		{"a build", func() *exec.Cmd {
			command := exec.Command("go", "env", "GOOS")
			command.Env = BuildCommand("runos").Env
			return command
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			for _, name := range []string{"HOME", "XDG_CONFIG_HOME", "USERPROFILE", "LocalAppData", "AppData"} {
				t.Setenv(name, home)
			}
			build(t, tc.command())
			if left := files(t, home); left != files(t, t.TempDir()) {
				t.Errorf("a Go command ran under the home folder of the test and left\n%s", left)
			}
		})
	}
}

// A program that is built as for a release has no guard: it uses the home folder of the person.
func TestAReleasedProgramHasNoGuard(t *testing.T) {
	m := newMachine(t)
	program := filepath.Join(t.TempDir(), "runos")
	build(t, exec.Command("go", "build", "-ldflags", "-X "+module+"/version.Version=1.2.3 -s -w", "-o", program, module))
	out, ok := m.run(t, program, []string{"HOME=" + m.home}, "config", "get")
	if !ok || !strings.Contains(out, "acct-marker") {
		t.Errorf("a released program does not read the config of the person: %v\n%s", ok, out)
	}
}

var (
	startsGo   = regexp.MustCompile(`exec\.Command(Context)?\(([^"()]+,\s*)?"go"`)
	setsGuard  = regexp.MustCompile(`testguard\.tempRoot`)
	thisFolder = filepath.Join("internal", "testprogram")
)

// Only this package may build the program for a test, and nothing else may switch the guards on.
func TestNoOtherPlaceBuildsAProgramForATest(t *testing.T) {
	root := filepath.Join("..", "..")
	seen := 0
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name, _ := filepath.Rel(root, path)
		if entry.IsDir() {
			if name == ".git" || name == thisFolder {
				return filepath.SkipDir
			}
			return nil
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.HasSuffix(name, "_test.go") {
			seen++
			if startsGo.Match(data) {
				t.Errorf("%s starts Go by itself: use testprogram.BuildCommand, which switches the guards on and keeps Go out of the home folder of a test", name)
			}
		}
		if setsGuard.Match(data) {
			t.Errorf("%s names the switch of the guards: only %s may, and never a release", name, thisFolder)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if seen < 100 {
		t.Errorf("saw only %d test files, so this test looks in the wrong place", seen)
	}
}

// files returns the path and the content of every file under dir.
func files(t *testing.T, dir string) string {
	t.Helper()
	var all strings.Builder
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		all.WriteString(path + "\n" + string(data) + "\n")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return all.String()
}
