package cmd

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"maps"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/deploy"
)

// FCR 754: apps pull --code --app-id unpacked the source into the per-app
// folder but stamped the directory-per-app default `sourceDir: ..`, so a
// deploy from the pulled folder uploaded the (empty) parent. With --code the
// default must be "", because the source lands beside the yaml.
func TestPulledSourceDirDefault(t *testing.T) {
	cases := []struct {
		def  string
		code bool
		want string
	}{
		{"..", true, ""},
		{"..", false, ".."},
		{"", true, ""},
	}
	for _, c := range cases {
		if got := pulledSourceDirDefault(c.def, c.code); got != c.want {
			t.Errorf("pulledSourceDirDefault(%q, %v) = %q, want %q", c.def, c.code, got, c.want)
		}
	}
}

// An explicit sourceDir (local yaml or server) is where deploy archives
// from, so pull --code must unpack there, not beside the yaml.
func TestPulledCodeRoot(t *testing.T) {
	appDir := filepath.Join(t.TempDir(), "runos.c1.a1")
	cases := []struct {
		sourceDir, want string
		wantErr         bool
	}{
		{"", appDir, false},
		{".", appDir, false},
		{"..", filepath.Dir(appDir), false},
		{"src", filepath.Join(appDir, "src"), false},
		{"/abs", "", true},
	}
	for _, c := range cases {
		got, err := pulledCodeRoot(appDir, c.sourceDir)
		if (err != nil) != c.wantErr || got.path != c.want {
			t.Errorf("pulledCodeRoot(%q) = (%q, %v), want (%q, err=%v)", c.sourceDir, got.path, err, c.want, c.wantErr)
		}
	}
}

// Pull and deploy must name the same directory for every sourceDir, so a
// deploy from a pulled folder archives the source pull unpacked.
func TestPulledCodeRootMatchesDeployArchiveRoot(t *testing.T) {
	appDir := filepath.Join(t.TempDir(), "runos.c1.a1")
	if err := os.MkdirAll(filepath.Join(appDir, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, sd := range []string{"", ".", "..", "src"} {
		pullRoot, err := pulledCodeRoot(appDir, sd)
		if err != nil {
			t.Fatal(err)
		}
		deployRoot, err := deploy.ResolveArchiveRoot(appDir, sd)
		if err != nil {
			t.Fatal(err)
		}
		if pullRoot.path != deployRoot {
			t.Errorf("sourceDir %q: pull unpacks into %q, deploy archives %q", sd, pullRoot.path, deployRoot)
		}
	}
}

// sourceDir can come from the server, so it decides nothing about the folders around the project.
func TestPulledCodeRootStaysInTheProject(t *testing.T) {
	base := t.TempDir()
	home := filepath.Join(base, "home")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	folder := func(parts ...string) string {
		dir := filepath.Join(append([]string{base}, parts...)...)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	folder("repo", ".git")
	inRepo := folder("repo", "infra", "runos", "api")
	inWorktree := folder("worktree", "infra", "api")
	if err := os.WriteFile(filepath.Join(base, "worktree", ".git"), []byte("gitdir: x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	started := folder("started")
	below := folder("started", "infra", "api")
	alone := folder("other", "api")
	layout := folder("other", "runos.c1.a1")
	folder("home", ".git")
	inHome := folder("home", "runos.c1.a1")
	project := folder("home", "project", "api")
	links := folder("linked")
	folder("linked", "src") // first: Windows makes a link to a folder only when the folder is there
	for link, target := range map[string]string{"away": alone, "gone": "../nothing", "inside": "src"} {
		if err := os.Symlink(target, filepath.Join(links, link)); err != nil {
			if runtime.GOOS == "windows" {
				t.Skipf("this Windows user may not make a link: %v", err)
			}
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		name, start, appDir, sourceDir string
		ok                             bool
	}{
		{"no sourceDir", started, inRepo, "", true},
		{"in the repository", started, inRepo, "../../../apps/web", true},
		{"the root of the repository", started, inRepo, "../../..", true},
		{"above the repository", started, inRepo, "../../../..", false},
		{"the root of a worktree", started, inWorktree, "../..", true},
		{"above a worktree", started, inWorktree, "../../..", false},
		{"the folder of the start", started, below, "../..", true},
		{"above the folder of the start", started, below, "../../..", false},
		{"the app folder itself", started, alone, ".", true},
		{"a new folder in it", started, alone, "src/new", true},
		{"an app folder that is not there yet", started, filepath.Join(started, "new", "runos.c1.a2"), "..", true},
		{"above a folder of the person's own", started, alone, "..", false},
		{"beside the folder of an app", started, layout, "..", true},
		{"two above the folder of an app", started, layout, "../..", false},
		{"the home folder", home, inHome, "..", false},
		{"above the home folder", home, inHome, "../..", false},
		{"a repository in the home folder is no limit", started, project, "..", false},
		{"a project in the home folder", home, project, ".", true},
		{"the home folder as the folder of the app", home, home, "", false},
		{"a link that leads away", started, links, "away", false},
		{"through a link that leads away", started, links, "away/new", false},
		{"a link that leads away to nothing", started, links, "gone", false},
		{"a link inside", started, links, "inside", true},
	} {
		t.Chdir(c.start)
		if _, err := pulledCodeRoot(c.appDir, c.sourceDir); (err == nil) != c.ok {
			t.Errorf("%s: %v, want ok %v", c.name, err, c.ok)
		}
	}
	if root := filepath.VolumeName(base) + string(filepath.Separator); !holdsHome(root) {
		t.Errorf("%s is no project folder", root)
	}
}

// runos deploy takes the names as they are written. With a link in them, pull uses the same folder or
// it refuses, and it still knows its own files.
func TestPulledCodeRootWithALinkIsTheOneOfDeploy(t *testing.T) {
	base := t.TempDir()
	t.Chdir(base)
	for _, dir := range []string{"work", "else/api", "repo/.git", "repo/apps", "repo/shared/api"} {
		if err := os.MkdirAll(filepath.Join(base, filepath.FromSlash(dir)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for link, target := range map[string]string{
		"work/api": "../else/api", "repo/apps/api": "../shared/api", "repo/shared/api/up": "../..",
	} {
		if err := os.Symlink(filepath.FromSlash(target), filepath.Join(base, filepath.FromSlash(link))); err != nil {
			if runtime.GOOS == "windows" {
				t.Skipf("this Windows user may not make a link: %v", err)
			}
			t.Fatal(err)
		}
	}
	for _, c := range []struct{ start, appDir, sourceDir string }{
		{".", "work/api", ".."}, {".", "work/api", "."}, {"work", "work/api", ".."}, {"else", "work/api", ".."},
		{"else", "repo/apps/api", ".."}, {"else", "repo/apps/api", ""}, {"else", "repo/shared/api", "up"},
	} {
		t.Chdir(filepath.Join(base, c.start))
		appDir := filepath.Join(base, filepath.FromSlash(c.appDir))
		folder, err := pulledCodeRoot(appDir, c.sourceDir)
		if err != nil {
			if c.start == "." || strings.HasPrefix(c.appDir, "repo") {
				t.Errorf("%v: %v", c, err)
			}
			continue
		}
		deployRoot, err := deploy.ResolveArchiveRoot(appDir, c.sourceDir)
		if err != nil {
			t.Fatal(err)
		}
		want, _ := os.Stat(deployRoot)
		if got, err := os.Stat(filepath.Join(folder.project, folder.rel)); err != nil || !os.SameFile(got, want) {
			t.Errorf("%v: pull unpacks into %s below %s, deploy archives %s", c, folder.rel, folder.project, deployRoot)
		}
	}

	appDir := filepath.Join(base, "repo", "shared", "api")
	if err := os.WriteFile(filepath.Join(appDir, "runos.yaml"), []byte("app: first\nid: app01\ncid: k1\naid: acc1\nsecretEnv: values.txt\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	folder, err := pulledCodeRoot(appDir, "up")
	if err != nil {
		t.Fatal(err)
	}
	if files := pulledFilesIn(folder, appDir, "k1", "app01"); !files["shared/api/values.txt"] {
		t.Errorf("the secret env file of the app is not in %v", files)
	}
}

// The check comes before the first write, and the same values work where they lead into the project.
func TestAPullKeepsToTheProjectFolder(t *testing.T) {
	const app = "/acc1/k1/apps/app01"
	world := func(sourceDir, deployType string) pullWorld {
		w := newPullWorld()
		w[app] = `{"id":"app01","name":"first","deployType":"` + deployType + `","sourceDir":"` + sourceDir + `","servicePortMappings":[{"port":3000,"standardHttps":true}]}`
		w[app+"/secret-env-vars"] = `{"envVars":{"TOKEN":"secret"}}`
		w[app+"/cli-archives"] = `{"cid":"k1","appId":"app01","archives":[{"cliUploadId":"up-1","pushTime":"2026-01-01T00:00:00Z"}]}`
		w[app+"/prepare-cli-pull"] = `{"downloadUrl":"{server}/archive"}`
		w["/archive"] = packed(t, map[string]string{
			"src/main.go":                   "package main\n",
			"runos.k1.app01/runos.yaml":     "from: the archive\n",
			"runos.k1.app01/Overrides/x":    "from: the archive\n",
			"runos.k1.app01/notes/own.conf": "from: the archive\n",
			"runos.k1.app02/runos.yaml":     "from: the archive\n",
			"runos.k2.app01.yaml":           "from: the archive\n",
		})
		return w
	}
	one := []string{"--app-id", "app01", "--cid", "k1"}
	code := append(one[:len(one):len(one)], "--code")
	for _, c := range []struct {
		name, sourceDir, deployType string
		args                        []string
		local                       string // the runos.yaml that is there before
		ok                          bool
		source                      string // where src/main.go must be, relative to the folder of the start
	}{
		{"no sourceDir", "", "cli", code, "", true, "runos.k1.app01"},
		{"beside the source", "..", "cli", code, "", true, "."},
		{"further up", "../..", "cli", code, "", false, ""},
		{"further up without the code", "../..", "cli", one, "", false, ""},
		{"beside the source without the code", "..", "cli", one, "", true, ""},
		{"further up, built from a repository", "../../..", "vcs", one, "", true, ""},
		{"a local value, the code only", "", "cli", append(one[:len(one):len(one)], "--code-version", "up-1"), "../..", false, ""},
		{"a local value without the code", "", "cli", append(one[:len(one):len(one)], "--force"), "../..", true, ""},
		{"a value in a file that this pull does not write", "../..", "cli", append(one[:len(one):len(one)], "--out", "runos.k1.app01"), ".", false, ""},
		{"a local value with the code", "", "cli", append(code[:len(code):len(code)], "--force"), "../..", false, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			parent := t.TempDir()
			start := filepath.Join(parent, "start")
			yaml := filepath.Join(start, "runos.k1.app01", "runos.yaml")
			if err := os.MkdirAll(start, 0o755); err != nil {
				t.Fatal(err)
			}
			if c.local != "" {
				if err := os.MkdirAll(filepath.Dir(yaml), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(yaml, []byte("app: first\nid: app01\ncid: k1\naid: acc1\nsourceDir: "+c.local+"\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			before := filesBelow(t, parent)
			exit, stdout, stderr := world(c.sourceDir, c.deployType).pull(t, start, append(c.args[:len(c.args):len(c.args)], "--json")...)
			after := filesBelow(t, parent)
			if c.ok != (exit == 0) {
				t.Errorf("exit %d, want ok %v\nstdout: %s\nstderr: %s", exit, c.ok, stdout, stderr)
			}
			if !c.ok {
				if !maps.Equal(before, after) {
					t.Errorf("a refused pull changed files: %v, then %v", before, after)
				}
				if !strings.Contains(stdout+stderr, "sourceDir") {
					t.Errorf("the reason is missing: %s, %s", stdout, stderr)
				}
				return
			}
			written := string(after["start/runos.k1.app01/runos.yaml"])
			if strings.Contains(written, "archive") || strings.Contains(written, "../../..") {
				t.Errorf("runos.yaml holds:\n%s", written)
			}
			if c.source == "" {
				return
			}
			if name := path.Join("start", c.source, "src/main.go"); after[name] == "" {
				t.Errorf("%s is missing in %v", name, slices.Collect(maps.Keys(after)))
			}
			if folder, _ := json.Marshal(filepath.Join(start, c.source)); !strings.Contains(stdout, `"folder": `+string(folder)) {
				t.Errorf("the output does not name the folder %s: %s", folder, stdout)
			}
			for name, content := range after {
				if strings.Contains(content, "from: the archive") {
					t.Errorf("%s comes from the archive", name)
				}
			}
		})
	}
}

// An entry that runos deploy packs and that pull leaves out makes the pull incomplete, by name.
func TestAPullNamesTheCodeThatItLeavesOut(t *testing.T) {
	const app = "/acc1/k1/apps/app01"
	w := newPullWorld()
	w[app+"/cli-archives"] = `{"cid":"k1","appId":"app01","archives":[{"cliUploadId":"up-1","pushTime":"2026-01-01T00:00:00Z"}]}`
	w[app+"/prepare-cli-pull"] = `{"downloadUrl":"{server}/archive"}`
	w["/archive"] = packed(t, map[string]string{"main.go": "package main\n", "Overrides/x.go": "package x\n", "Icon\r": ""})
	start := t.TempDir()
	exit, stdout, stderr := w.pull(t, start, "--app-id", "app01", "--cid", "k1", "--code")
	if exit != 1 || !strings.Contains(stdout, `"Icon\r", "Overrides"`) || strings.Contains(stdout+stderr, "\r") {
		t.Errorf("exit %d\nstdout: %q\nstderr: %q", exit, stdout, stderr)
	}
	if after := filesBelow(t, start); after["runos.k1.app01/main.go"] == "" {
		t.Errorf("the other files were not written: %v", after)
	}
}

// packed returns an archive as runos deploy makes it.
func packed(t *testing.T, files map[string]string) string {
	t.Helper()
	var out bytes.Buffer
	gz := gzip.NewWriter(&out)
	tw := tar.NewWriter(gz)
	for _, name := range slices.Sorted(maps.Keys(files)) {
		if err := tw.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: 0o644, Size: int64(len(files[name]))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(files[name])); err != nil {
			t.Fatal(err)
		}
	}
	if tw.Close() != nil || gz.Close() != nil {
		t.Fatal("close the archive")
	}
	return out.String()
}

// filesBelow returns the content of every file below dir, by its slash-separated path.
func filesBelow(t *testing.T, dir string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(dir, func(name string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, name)
		if d.IsDir() {
			files[filepath.ToSlash(rel)+"/"] = "folder"
			return nil
		}
		content, err := os.ReadFile(name)
		files[filepath.ToSlash(rel)] = string(content)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}
