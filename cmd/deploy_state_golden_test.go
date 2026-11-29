package cmd

import (
	"flag"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var updateDeployGolden = flag.Bool("update-deploy-golden", false, "rewrite cmd/testdata/deploy_state_golden from the per-reader run")

// deployStateFallbackNote is the start of the one stderr line the CLI
// prints when deploy-state answers 404 and it uses the per-reader reads.
const deployStateFallbackNote = "Note: the deploy-state read answered 404"

// goldenScenario is one deploy of the world's app from one local tree.
type goldenScenario struct {
	name  string
	flags map[string]string
}

var goldenScenarios = []goldenScenario{
	{name: "force-follow", flags: map[string]string{"force": "true", "follow": "true"}},
	{name: "force-nofollow", flags: map[string]string{"force": "true"}},
	{name: "drift-refused", flags: map[string]string{}},
}

// writeWorldTree writes the local tree every golden scenario deploys: a
// pulled yaml without the server's custom domain, a secret file whose
// value differs from the server, a plain env file that lacks one server
// key, and a sidecar one archive behind the server.
func writeWorldTree(t *testing.T) string {
	t.Helper()
	yamlPath := writeDeployFixture(t, strings.Join([]string{
		"app: demo",
		"id: " + worldAppID,
		"cid: k1",
		"aid: acc1",
		"deployType: cli",
		"servicePortMappings:",
		"  - port: 3000",
		"    standardHttps: true",
		"requires:",
		"  db:",
		"    type: postgresql",
		"",
	}, "\n"))
	dir := filepath.Dir(yamlPath)
	files := map[string]string{
		".runos.k1." + worldAppID + ".env":            "API_TOKEN=local-token\n",
		"runos.k1." + worldAppID + ".config.env":      "LOG_LEVEL=debug\n",
		".runos.k1." + worldAppID + ".source-version": "up-1\n",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	return yamlPath
}

// goldenRun is what one deploy printed and left on disk, with the temp
// directory and the fake's URL replaced by placeholders.
type goldenRun struct {
	stdout, stderr, err, files string
}

func (r goldenRun) String() string {
	return "== error ==\n" + r.err + "\n== stdout ==\n" + r.stdout + "== stderr ==\n" + r.stderr + "== files ==\n" + r.files
}

var archiveSizeLine = regexp.MustCompile(`(?m)^Archive size: [0-9]+ bytes$`)

// normaliseArchiveSize hides the archive size: the size follows the owner
// fields of the tar header, so it changes with the user that runs the tests.
func normaliseArchiveSize(s string) string {
	return archiveSizeLine.ReplaceAllString(s, "Archive size: <SIZE> bytes")
}

// runWorldDeploy deploys the world's app once with the scenario's flags.
func runWorldDeploy(t *testing.T, w *stateWorld, sc goldenScenario) goldenRun {
	t.Helper()
	srv := w.serve()
	setupDeployTestEnv(t, srv.URL)
	yamlPath := writeWorldTree(t)
	dir := filepath.Dir(yamlPath)

	c := newDeployTestCmd()
	flags := map[string]string{"config": yamlPath, "yes": "true"}
	for k, v := range sc.flags {
		flags[k] = v
	}
	for k, v := range flags {
		if err := c.Flags().Set(k, v); err != nil {
			t.Fatalf("set --%s: %v", k, err)
		}
	}
	var runErr error
	var stdout string
	stderr := captureStderr(t, func() {
		stdout = captureStdout(t, func() { runErr = runDeploy(c, nil) })
	})
	norm := func(s string) string {
		s = strings.ReplaceAll(s, dir, "<DIR>")
		return strings.ReplaceAll(s, srv.URL, "<URL>")
	}
	// The fake serves plain http, so every API client the CLI builds
	// prints this warning once. How many clients a deploy builds is
	// wiring, not output a person sees against an https server.
	var keptErr []string
	for _, line := range strings.SplitAfter(stderr, "\n") {
		if !strings.HasPrefix(line, "Warning: API URL uses non-HTTPS scheme") {
			keptErr = append(keptErr, line)
		}
	}
	stderr = strings.Join(keptErr, "")
	errText := "<nil>"
	if runErr != nil {
		errText = runErr.Error()
	}
	var files strings.Builder
	for _, name := range []string{
		"runos.yaml",
		".runos.k1." + worldAppID + ".env",
		"runos.k1." + worldAppID + ".config.env",
		".runos.k1." + worldAppID + ".source-version",
	} {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			fmt.Fprintf(&files, "-- %s: %v\n", name, err)
			continue
		}
		fmt.Fprintf(&files, "-- %s\n%s", name, b)
	}
	return goldenRun{stdout: normaliseArchiveSize(norm(stdout)), stderr: norm(stderr), err: norm(errText), files: norm(files.String())}
}

// withoutFallbackNote removes the one 404 fallback line, so a fallback
// run compares with the golden capture of the code before story 490.
func withoutFallbackNote(stderr string) (string, int) {
	var kept []string
	n := 0
	for _, line := range strings.SplitAfter(stderr, "\n") {
		if strings.HasPrefix(line, deployStateFallbackNote) {
			n++
			continue
		}
		kept = append(kept, line)
	}
	return strings.Join(kept, ""), n
}

func goldenPath(name string) string {
	return filepath.Join("testdata", "deploy_state_golden", name+".txt")
}

// TestDeployStateGolden_PerReader is story 490 test 1 (criterion 4). The
// golden files were captured from the code before story 490, over the
// per-reader routes, with deploy-state answering 404. The same server
// state must print the same bytes and leave the same files.
func TestDeployStateGolden_PerReader(t *testing.T) {
	for _, sc := range goldenScenarios {
		t.Run(sc.name, func(t *testing.T) {
			w := newStateWorld(t)
			w.stateStatus = http.StatusNotFound
			run := runWorldDeploy(t, w, sc)
			run.stderr, _ = withoutFallbackNote(run.stderr)
			got := run.String()
			if *updateDeployGolden {
				if err := os.MkdirAll(filepath.Dir(goldenPath(sc.name)), 0755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(goldenPath(sc.name), []byte(got), 0644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(goldenPath(sc.name))
			if err != nil {
				t.Fatalf("read golden: %v", err)
			}
			if got != string(want) {
				t.Errorf("output differs from the golden capture %s\n--- got ---\n%s\n--- want ---\n%s", goldenPath(sc.name), got, want)
			}
		})
	}
}

// TestNormaliseArchiveSize is story 541 test 1: only the archive size line
// loses its number, and every other line keeps its bytes.
func TestNormaliseArchiveSize(t *testing.T) {
	tests := []struct {
		name, in, want string
	}{
		{"root size", "Archive size: 128 bytes\n", "Archive size: <SIZE> bytes\n"},
		{"host user size", "Archive size: 144 bytes\n", "Archive size: <SIZE> bytes\n"},
		{"among other lines",
			"Creating archive...\nArchive size: 136 bytes\nUploading...\n",
			"Creating archive...\nArchive size: <SIZE> bytes\nUploading...\n"},
		{"no trailing newline", "Archive size: 7 bytes", "Archive size: <SIZE> bytes"},
		{"other numbers stay", "Replicas: 3\nPort 3000 bytes\n", "Replicas: 3\nPort 3000 bytes\n"},
		{"not at line start", "Note: Archive size: 128 bytes\n", "Note: Archive size: 128 bytes\n"},
		{"no digits", "Archive size: unknown bytes\n", "Archive size: unknown bytes\n"},
		{"other unit", "Archive size: 128 KB\n", "Archive size: 128 KB\n"},
		{"empty", "", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := normaliseArchiveSize(tc.in); got != tc.want {
				t.Errorf("normaliseArchiveSize(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}
