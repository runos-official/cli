package cmd

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// codeFolder is the folder that pull --code unpacks into, and the project folder that holds it.
type codeFolder struct {
	path    string // for messages
	project string
	rel     string // the folder, relative to project
}

// pulledCodeRoot returns the directory apps pull --code unpacks into: the archive root that the yaml's
// sourceDir names, relative to appDir. runos deploy archives from that same root, so pull and deploy
// agree on where the source lives.
//
// sourceDir can come from the server, and pull writes it into the yaml. So it may name only a folder of
// the project (see projectFolder), and never the home folder or one above it.
func pulledCodeRoot(appDir, sourceDir string) (codeFolder, error) {
	sourceDir = strings.TrimSpace(sourceDir)
	if filepath.IsAbs(sourceDir) || filepath.VolumeName(sourceDir) != "" || strings.HasPrefix(sourceDir, "/") || strings.HasPrefix(sourceDir, `\`) {
		return codeFolder{}, fmt.Errorf("sourceDir must be relative (got %q)", sourceDir)
	}
	appReal, err := realPath(appDir)
	if err != nil {
		return codeFolder{}, err
	}
	// Join before the links are followed, as runos deploy does: ".." of a linked folder is the folder
	// that holds the link.
	f := codeFolder{path: filepath.Join(appDir, sourceDir), project: projectFolder(appReal)}
	folder, err := realPath(f.path)
	if err != nil {
		return codeFolder{}, fmt.Errorf("sourceDir %q does not lead to a folder: %w", sourceDir, err)
	}
	if holdsHome(folder) {
		return codeFolder{}, fmt.Errorf("sourceDir %q leads to %s, which is your home folder or a folder above it: start the command in a project folder", sourceDir, folder)
	}
	f.rel, err = filepath.Rel(f.project, folder)
	if err != nil || !filepath.IsLocal(f.rel) {
		return codeFolder{}, fmt.Errorf("sourceDir %q leads to %s, outside the project folder %s: start the command in a folder that holds both", sourceDir, folder, f.project)
	}

	// The names are fine. The system says where they lead when there are links on the disk.
	root, err := os.OpenRoot(f.project)
	if errors.Is(err, fs.ErrNotExist) {
		return f, nil // a new folder holds no links
	}
	if err != nil {
		return codeFolder{}, fmt.Errorf("open the project folder: %w", err)
	}
	defer root.Close()
	info, err := root.Stat(f.rel)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return f, nil
	case err != nil:
		return codeFolder{}, fmt.Errorf("sourceDir %q does not lead to a folder in the project folder %s: %w", sourceDir, f.project, err)
	case !info.IsDir():
		return codeFolder{}, fmt.Errorf("sourceDir %q leads to %s, which is not a folder", sourceDir, folder)
	}
	return f, nil
}

// open makes the folder and opens it, both through the project folder.
func (f codeFolder) open() (*os.Root, error) {
	if err := os.MkdirAll(f.project, 0755); err != nil {
		return nil, err
	}
	project, err := os.OpenRoot(f.project)
	if err != nil {
		return nil, err
	}
	defer project.Close()
	if err := project.MkdirAll(f.rel, 0755); err != nil {
		return nil, err
	}
	return project.OpenRoot(f.rel)
}

// projectFolder returns the largest folder around appDir that the person chose: the git repository, the
// folder where the command was started, or the folder that holds the folder of the app
// (runos.<cid>.<id>). Without one of these it is appDir. The home folder, and one above it, is no
// project folder: some people keep a git repository of their settings there.
func projectFolder(appDir string) string {
	project := appDir
	consider := func(dir string) {
		rel, err := filepath.Rel(dir, project)
		if err == nil && filepath.IsLocal(rel) && !holdsHome(dir) {
			project = dir
		}
	}
	if layout, err := filepath.Match("runos.*.*", strings.ToLower(filepath.Base(appDir))); err == nil && layout {
		consider(filepath.Dir(appDir))
	}
	if cwd, err := os.Getwd(); err == nil {
		if cwd, err = realPath(cwd); err == nil {
			consider(cwd)
		}
	}
	for dir := appDir; ; dir = filepath.Dir(dir) {
		// A folder in a clone, a file in a worktree.
		if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
			consider(dir)
			break
		}
		if dir == filepath.Dir(dir) {
			break
		}
	}
	return project
}

// holdsHome reports whether dir is the root of a disk, the home folder, or a folder above it.
func holdsHome(dir string) bool {
	if dir == filepath.Dir(dir) {
		return true
	}
	info, err := os.Stat(dir)
	if err != nil {
		return false // a folder that is not there holds nothing
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return false
	}
	if home, err = realPath(home); err != nil {
		return false
	}
	for ; ; home = filepath.Dir(home) {
		if above, err := os.Stat(home); err == nil && os.SameFile(above, info) {
			return true
		}
		if home == filepath.Dir(home) {
			return false
		}
	}
}

// realPath returns the absolute path without links. The end of the path may be missing on the disk.
func realPath(name string) (string, error) {
	name, err := filepath.Abs(name)
	if err != nil {
		return "", err
	}
	missing := ""
	for {
		real, err := filepath.EvalSymlinks(name)
		if err == nil {
			return filepath.Join(real, missing), nil
		}
		if !errors.Is(err, fs.ErrNotExist) || name == filepath.Dir(name) {
			return "", err
		}
		missing = filepath.Join(filepath.Base(name), missing)
		name = filepath.Dir(name)
	}
}
