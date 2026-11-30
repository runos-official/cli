package cmd

import (
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/spf13/cobra"
)

// newDeployTestCmd builds a cobra.Command with the same flag shape as
// the real deployCmd, without reusing the shared package-level
// variable (avoids cross-test flag-state leakage, matching
// newFollowTestCmd's rationale).
func newDeployTestCmd() *cobra.Command {
	c := &cobra.Command{Use: "deploy"}
	c.Flags().StringP("config", "c", "runos.yaml", "")
	c.Flags().StringP("cid", "", "", "")
	c.Flags().BoolP("follow", "f", false, "")
	c.Flags().BoolP("json", "j", false, "")
	c.Flags().Bool("force", false, "")
	c.Flags().BoolP("yes", "y", false, "")
	c.Flags().String("app", "", "")
	c.Flags().String("sha", "", "")
	c.Flags().Bool("allow-dirty", false, "")
	c.Flags().StringArray("build-arg", nil, "")
	c.Flags().Bool("dry-run", false, "")
	addRetiredScopedFlag(c)
	return c
}

// deployRequestLog is a thread-safe recorder of every path a test
// server saw.
type deployRequestLog struct {
	mu    sync.Mutex
	paths []string
}

func (l *deployRequestLog) record(path string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.paths = append(l.paths, path)
}

func (l *deployRequestLog) hit(path string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, p := range l.paths {
		if p == path {
			return true
		}
	}
	return false
}

func (l *deployRequestLog) any(pred func(string) bool) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, p := range l.paths {
		if pred(p) {
			return true
		}
	}
	return false
}

// setupDeployTestEnv points config.Load, auth.ResolveToken and the
// deploy Service at a disposable, network-free fixture: a HOME under
// t.TempDir() with a config.json already on disk (so config.Load
// takes the "read from disk" branch and never calls FetchRemoteConfig
// over the network -- AI-first-go.md requires tests stay network-
// free), RUNOS_API_KEY for a zero-network token resolution, and
// RUNOS_API_URL pointed at the fixture server.
func setupDeployTestEnv(t *testing.T, apiURL string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	runosDir := filepath.Join(home, ".runos")
	if err := os.MkdirAll(runosDir, 0755); err != nil {
		t.Fatalf("mkdir .runos: %v", err)
	}
	if err := os.WriteFile(filepath.Join(runosDir, "config.json"), []byte(`{"account_id":"acc1"}`), 0644); err != nil {
		t.Fatalf("write config.json: %v", err)
	}
	t.Setenv("RUNOS_API_KEY", "test-key")
	t.Setenv("RUNOS_ACCOUNT_ID", "acc1")
	t.Setenv("RUNOS_API_URL", apiURL)
}

// writeDeployFixture writes a runos.yaml (given verbatim, caller's
// responsibility to shape it) plus the Dockerfile ResolveDockerfilePath
// requires to exist on disk, into a fresh temp directory, and returns
// the yaml's absolute path.
func writeDeployFixture(t *testing.T, yaml string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Dockerfile"), []byte("FROM scratch\n"), 0644); err != nil {
		t.Fatalf("write Dockerfile: %v", err)
	}
	yamlPath := filepath.Join(dir, "runos.yaml")
	if err := os.WriteFile(yamlPath, []byte(yaml), 0644); err != nil {
		t.Fatalf("write runos.yaml: %v", err)
	}
	return yamlPath
}
