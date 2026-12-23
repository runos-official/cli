package mcp

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/manifest"
)

// FCR 2911: TestMCPDeployAndJobsFollow_MatchNativeRoutes starts the binary itself, so an argument or
// a variable that a tool handler adds passes it. Here both tools run through the tool dispatch, and
// a wrapper records what the child process really got.
func TestMCPDispatchOfDeployAndJobsFollowRunsTheNativeCommands(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the recorder is a shell script")
	}
	binPath := buildRunosBinaryForTest(t)
	srv, requests, reset := startParityServer(t)
	home := setupEntryPointConfig(t, srv.URL)
	// The real CLI refuses a variable that is set and empty.
	for _, name := range []string{"RUNOS_API_KEY", "RUNOS_ACCOUNT_ID", "RUNOS_CLUSTER_ID", "RUNOS_API_URL"} {
		os.Unsetenv(name)
	}
	t.Setenv("RUNOS_SCOPED", "")
	os.Unsetenv("RUNOS_SCOPED")

	record := filepath.Join(t.TempDir(), "record")
	wrapper := filepath.Join(t.TempDir(), "runos")
	script := "#!/bin/sh\n{ echo \"args: $*\"; env | grep '^RUNOS_'; } >> '" + record + "'\nexec '" + binPath + "' \"$@\"\n"
	if err := os.WriteFile(wrapper, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	useRunosBinary(t, wrapper)

	checkout := func(t *testing.T) string {
		t.Helper()
		dir := t.TempDir()
		for name, text := range map[string]string{"Dockerfile": "FROM scratch\n", "runos.yaml": "app: demo\nid: app01\ndeployType: cli\nport: 3000\n"} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		return filepath.Join(dir, "runos.yaml")
	}

	for _, tc := range []struct {
		tool, category string
		args           func(yaml string) map[string]any
		native         func(yaml string) []string
	}{
		{"deploy", "sensitive_write",
			func(yaml string) map[string]any { return map[string]any{"cid": "cluster1", "yaml_file": yaml} },
			func(yaml string) []string {
				return buildDeployArgs(map[string]any{"cid": "cluster1", "yaml_file": yaml})
			}},
		{"jobs_follow", "read",
			func(string) map[string]any { return map[string]any{"job_id": parityJobID} },
			func(string) []string { return []string{"follow", parityJobID} }},
	} {
		t.Run(tc.tool, func(t *testing.T) {
			m := &manifest.Manifest{Commands: []manifest.Command{{Command: "deploy", MCP: []string{"sensitive_write"}}}}
			s := NewServer(m, NewCommandExecutor(m, srv.URL), "test", tc.category)
			s.bootstrapped = true
			s.topicsRead = map[string]struct{}{bootstrapTopicKey: {}}

			_ = os.Remove(record)
			reset()
			yaml := checkout(t)
			if result := callTool(t, s, tc.tool, tc.args(yaml)); result.IsError {
				t.Fatalf("the tool failed: %s", result.Content[0].Text)
			}
			routes := requests()
			got, err := os.ReadFile(record)
			if err != nil {
				t.Fatal(err)
			}
			if want := "args: " + strings.Join(tc.native(yaml), " ") + "\n"; string(got) != want {
				t.Errorf("the child process got\n%swant\n%s", got, want)
			}

			reset()
			yaml = checkout(t)
			native := exec.Command(binPath, tc.native(yaml)...)
			native.Dir = filepath.Dir(yaml)
			native.Env = buildEntryPointSubprocessEnv(home)
			if out, err := native.CombinedOutput(); err != nil {
				t.Fatalf("the native command: %v\n%s", err, out)
			}
			if want := requests(); len(want) == 0 || strings.Join(routes, "\n") != strings.Join(want, "\n") {
				t.Errorf("routes of the tool:\n%s\nof the native command:\n%s", strings.Join(routes, "\n"), strings.Join(want, "\n"))
			}
		})
	}
}
