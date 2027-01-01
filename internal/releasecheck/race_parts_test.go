package releasecheck

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// raceGo is a go program that knows the tests in STUB_TESTS and the packages in STUB_PACKAGES. `go test`
// writes down its arguments and "runs" each test that -run names, but never the one in STUB_LOSE.
const raceGo = `#!/bin/bash
case "$1 $2" in
  "env "*) echo "/stub/$2"; exit;;
  "telemetry "*) exit;;
  "list -m") echo example.test/cli; exit;;
  "list ./...") printf '%s\n' $STUB_PACKAGES; exit;;
esac
[ "$1" = test ] || exit 2
printf '%s\n' "$*" >> "$STUB_LOG"
while [ $# -gt 0 ]; do
  case "$1" in
    -list) printf '%s' "${STUB_TEXT:-}"; printf '%s\n' $STUB_TESTS "ok  	example.test/cli/cmd	0.1s"; exit;;
    -run) for name in $STUB_TESTS; do
        if [[ "$name" =~ $2 && "$name" != "${STUB_LOSE:-}" ]]; then
          printf 'no line end=== RUN   %s\n=== RUN   %s/a case\n' "$name" "$name"
        fi
      done;;
  esac
  shift
done
exit "${STUB_EXIT:-0}"
`

func newRaceScript(t *testing.T) (*stubbedRelease, []string, []string) {
	t.Helper()
	s := newStubbedRelease(t, false)
	if err := os.WriteFile(filepath.Join(filepath.Dir(s.dir), "bin", "go"), []byte(raceGo), 0o755); err != nil {
		t.Fatal(err)
	}
	tests := []string{"Example", "ExampleName_suffix", "FuzzName"}
	for i := range 60 {
		tests = append(tests, fmt.Sprintf("TestNumber%d", i))
	}
	packages := []string{"example.test/cli", "example.test/cli/cmd", "example.test/cli/cmd/tool", "example.test/cli/internal/cmd"}
	s.env = append(s.env, "STUB_TESTS="+strings.Join(tests, " "), "STUB_PACKAGES="+strings.Join(packages, " "))
	return s, tests, packages
}

func (s *stubbedRelease) raceParts(t *testing.T) []string {
	t.Helper()
	out, err := s.run("go_test_race.sh", nil, "--parts")
	if err != nil {
		t.Fatalf("--parts: %v\n%s", err, out)
	}
	return strings.Fields(out)
}

func TestTheRacePartsRunEveryTestOnce(t *testing.T) {
	s, tests, packages := newRaceScript(t)
	ran := regexp.MustCompile(`=== RUN   (\w+)\n`)
	var got, gotPackages []string
	for _, part := range s.raceParts(t) {
		if err := os.RemoveAll(s.log); err != nil {
			t.Fatal(err)
		}
		out, err := s.run("go_test_race.sh", nil, part, "-coverprofile=c.out")
		if err != nil {
			t.Fatalf("%s: %v\n%s", part, err, out)
		}
		raw, err := os.ReadFile(s.log)
		if err != nil {
			t.Fatal(err)
		}
		calls := strings.Split(strings.TrimSpace(string(raw)), "\n")
		args := strings.Fields(calls[len(calls)-1])
		if !slices.Contains(args, "-race") || !slices.Contains(args, "-coverprofile=c.out") || strings.Contains(string(raw), "-timeout") {
			t.Errorf("%s: go %v", part, args)
		}
		names := ran.FindAllStringSubmatch(out, -1)
		if part != "rest" && len(names) == 0 {
			t.Errorf("%s runs no test", part)
		}
		for _, name := range names {
			got = append(got, name[1])
		}
		for _, arg := range args {
			if part == "rest" && strings.HasPrefix(arg, "example.test/") {
				gotPackages = append(gotPackages, arg)
			}
		}
		if part != "rest" && args[len(args)-1] != "./cmd" {
			t.Errorf("%s: go %v, want only ./cmd", part, args)
		}
	}
	slices.Sort(got)
	slices.Sort(tests)
	if !slices.Equal(got, tests) {
		t.Errorf("the parts ran %v, want each of %v once", got, tests)
	}
	gotPackages = append(gotPackages, "example.test/cli/cmd")
	slices.Sort(gotPackages)
	slices.Sort(packages)
	if !slices.Equal(gotPackages, packages) {
		t.Errorf("packages %v, want each of %v once", gotPackages, packages)
	}
}

func TestARacePartFails(t *testing.T) {
	s, _, _ := newRaceScript(t)
	for _, test := range []struct {
		name string
		env  string
		want string
		all  bool
	}{
		{"when a test of it did not run", "STUB_LOSE=TestNumber7", "did not run:\nTestNumber7\n", false},
		{"when its tests fail", "STUB_EXIT=1", "", true},
		{"when Go names no test", "STUB_TESTS=", "", true},
		{"when text hides the name of a test", "STUB_TEXT=text without a line end", "text without a line endExample", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			var failed, parts []string
			for _, part := range s.raceParts(t) {
				if part == "rest" {
					continue
				}
				parts = append(parts, part)
				if out, err := s.run("go_test_race.sh", []string{test.env}, part); err != nil && strings.Contains(out, test.want) {
					failed = append(failed, part)
				}
			}
			if test.all && !slices.Equal(failed, parts) || !test.all && len(failed) != 1 {
				t.Errorf("only %v of %v failed", failed, parts)
			}
		})
	}
	if out, err := s.run("go_test_race.sh", nil, "no-such-part"); err == nil {
		t.Errorf("an unknown part passed: %s", out)
	}
}

func TestTheWorkflowRunsEachRacePart(t *testing.T) {
	s, _, _ := newRaceScript(t)
	raw, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", "ci.yml"))
	if err != nil {
		t.Fatal(err)
	}
	list := regexp.MustCompile(`(?m)^ +part: \[(.+)\]$`).FindSubmatch(raw)
	if list == nil {
		t.Fatal("ci.yml has no list of parts")
	}
	if got, want := strings.Split(string(list[1]), ", "), s.raceParts(t); !slices.Equal(got, want) {
		t.Errorf("ci.yml runs the parts %v, want %v", got, want)
	}
	if !strings.Contains(string(raw), "run: scripts/go_test_race.sh ${{ matrix.part }} ") {
		t.Error("ci.yml does not run scripts/go_test_race.sh with the part of the matrix")
	}
}
