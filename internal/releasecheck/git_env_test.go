package releasecheck

import (
	"crypto/sha256"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The replays commit, tag and push, with force too. Git sets GIT_DIR and more for each
// program that a hook starts, so a replay that keeps them works on the repository of the
// caller. Here the caller is a throwaway repository without an origin, and the replay runs
// from a copy of the scripts, so the test does no harm when it fails.
func TestReplaysLeaveTheRepositoryOfTheCallerAlone(t *testing.T) {
	for _, tool := range []string{"git", "bash", "python3", "shasum"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
	}
	for _, script := range []string{"record_ref_replay.sh", "hotfix_replay.sh"} {
		t.Run(script, func(t *testing.T) {
			root := t.TempDir()
			repo := filepath.Join(root, "repo")
			for _, dir := range []string{"scripts", ".foreman"} {
				if err := os.CopyFS(filepath.Join(repo, dir), os.DirFS(filepath.Join("..", "..", dir))); err != nil {
					t.Fatal(err)
				}
			}
			hookRepo := newCaller(t)
			before := fileSums(t, hookRepo.root)
			cmd := exec.Command("bash", filepath.Join(repo, "scripts", script))
			cmd.Dir = root
			cmd.Env = append(os.Environ(), hookRepo.hookEnv...)
			out, err := cmd.CombinedOutput()
			if after := fileSums(t, hookRepo.root); after != before {
				t.Errorf("the replay changed the repository of the caller\n--- before ---\n%s\n--- after ---\n%s", before, after)
			}
			if err != nil {
				t.Errorf("%s failed: %v\n%s", script, err, out)
			}
		})
	}
}

// caller stands in for the repository whose hook starts the tests.
type caller struct {
	root    string
	hookEnv []string
}

func newCaller(t *testing.T) caller {
	t.Helper()
	root := t.TempDir()
	work := filepath.Join(root, "work")
	hooks := filepath.Join(root, "hooks")
	for _, d := range []string{work, hooks} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for name, text := range map[string]string{
		filepath.Join(work, "file.txt"):    "the work of the caller\n",
		filepath.Join(hooks, "pre-commit"): "#!/bin/sh\necho ran >> '" + filepath.Join(root, "hook-ran") + "'\n",
	} {
		if err := os.WriteFile(name, []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{
		{"init", "--quiet", "--initial-branch=dev"},
		{"add", "-A"},
		{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "maintenance.auto=false", "commit", "--quiet", "-m", "the work of the caller"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = work
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_CONFIG_NOSYSTEM=1"}
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	dir := filepath.Join(work, ".git")
	return caller{root: root, hookEnv: []string{
		"GIT_DIR=" + dir, "GIT_COMMON_DIR=" + dir, "GIT_WORK_TREE=" + work, "GIT_INDEX_FILE=" + filepath.Join(dir, "index"),
		"GIT_OBJECT_DIRECTORY=" + filepath.Join(dir, "objects"), "GIT_PREFIX=",
		"GIT_CONFIG_PARAMETERS='core.hooksPath'='" + hooks + "'",
	}}
}

// fileSums names every file under root with a hash of its content, in path order.
func fileSums(t *testing.T, root string) string {
	t.Helper()
	var b strings.Builder
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		raw, err := os.ReadFile(p)
		rel, _ := filepath.Rel(root, p)
		fmt.Fprintf(&b, "%s %x\n", rel, sha256.Sum256(raw))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return b.String()
}
