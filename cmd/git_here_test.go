package cmd

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// gitHere returns a git command for the repository of its working directory. Git sets
// GIT_DIR and more for each program that a hook starts, and with them git reads and
// writes the repository of the caller, so the command gets none of these variables.
func gitHere(t *testing.T, args ...string) *exec.Cmd {
	t.Helper()
	list := exec.Command("git", "rev-parse", "--local-env-vars")
	list.Env = []string{"PATH=" + os.Getenv("PATH")}
	out, err := list.Output()
	local := strings.Fields(string(out))
	if err != nil || !slices.Contains(local, "GIT_DIR") {
		t.Fatalf("cannot read the variables that git keeps for one repository: %v, %q", err, out)
	}
	cmd := exec.Command("git", args...)
	for _, kv := range os.Environ() {
		if name, _, _ := strings.Cut(kv, "="); !slices.Contains(local, name) {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	return cmd
}

func TestGitHereIgnoresTheRepositoryOfTheCaller(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	here, caller := filepath.Join(root, "here"), filepath.Join(root, "caller")
	for _, dir := range []string{here, caller} {
		init := exec.Command("git", "init", "--quiet", dir)
		init.Env = []string{"PATH=" + os.Getenv("PATH"), "GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_CONFIG_NOSYSTEM=1"}
		if out, err := init.CombinedOutput(); err != nil {
			t.Fatalf("git init: %v\n%s", err, out)
		}
	}
	t.Setenv("GIT_DIR", filepath.Join(caller, ".git"))
	t.Setenv("GIT_WORK_TREE", caller)
	cmd := gitHere(t, "rev-parse", "--show-toplevel")
	cmd.Dir = here
	out, err := cmd.CombinedOutput()
	if got := strings.TrimSpace(string(out)); err != nil || got != here {
		t.Errorf("git works on %q, want %q (%v)", got, here, err)
	}
}
