package apps

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/runos-official/cli/internal/deploy"
)

// maxArchiveBytes caps total decompressed size. The deploy upload limit
// is 500 MB, so 1 GB headroom protects against a malicious or buggy
// server returning an unbounded archive.
const maxArchiveBytes int64 = 1 << 30

// ExtractTarGz streams a gzipped tarball into the folder root. The archive may hold what runos deploy
// packs: files and folders that are not hidden, and .dockerignore. Anything else, and a name that does
// not lie in root, ends it with an error. Every step on the disk goes through root, so the system
// itself refuses a step that leaves it.
//
// skipPaths is a set of slash-separated paths relative to root that the extractor must NOT touch.
// The CLI uses it to keep pulled config files (runos.yaml, .env, .secret-files/, overrides/)
// authoritative when the archive is a frozen snapshot of the user's old working directory. The config
// of every other app and service, by the names of RunOS, is not touched either.
//
// Returns the count of regular files actually written, and the entries that were left out although
// runos deploy packs them: a name of RunOS in other capitals, or a name with control characters.
func ExtractTarGz(r io.Reader, root *os.Root, skipPaths map[string]bool) (written int, leftOut []string, err error) {
	gzr, err := gzip.NewReader(r)
	if err != nil {
		return 0, nil, fmt.Errorf("gzip open: %w", err)
	}
	defer gzr.Close()

	x := &extraction{root: root, skip: skipPaths, folders: map[string]bool{".": false}, leftOut: map[string]bool{}}
	for name := range skipPaths {
		if info, err := root.Stat(filepath.FromSlash(name)); err == nil {
			x.kept = append(x.kept, info)
		}
	}

	tr := tar.NewReader(io.LimitReader(gzr, maxArchiveBytes))
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return written, slices.Sorted(maps.Keys(x.leftOut)), nil
		}
		if err != nil {
			return written, nil, fmt.Errorf("tar read: %w", err)
		}
		if hdr.Typeflag == tar.TypeXGlobalHeader {
			continue // git archive writes one; it is no file
		}
		if strings.ContainsFunc(hdr.Name, unicode.IsControl) {
			x.leftOut[hdr.Name] = true // macOS has such a file: the icon of a folder
			continue
		}
		name, err := entryName(hdr.Name, runtime.GOOS == "windows")
		if err != nil {
			return written, nil, err
		}
		if hdr.Typeflag != tar.TypeReg && hdr.Typeflag != tar.TypeDir {
			return written, nil, fmt.Errorf("archive entry %q is not a file or a folder, and runos deploy packs nothing else", hdr.Name)
		}
		if name == "." || x.isSkipped(name, hdr.Typeflag == tar.TypeDir) {
			continue
		}
		if visible := strings.TrimSuffix("x/"+name, "/.dockerignore"); deploy.IsHidden(visible) {
			return written, nil, fmt.Errorf("archive entry %q is hidden, and runos deploy packs no hidden files", hdr.Name)
		}
		if hdr.Typeflag == tar.TypeDir {
			_, err = x.folder(name)
		} else {
			var wrote bool
			wrote, err = x.file(name, hdr.Mode&0o111 != 0, tr)
			if wrote {
				written++
			}
		}
		if err != nil {
			return written, nil, fmt.Errorf("archive entry %q: %w", hdr.Name, err)
		}
	}
}

// shortName has the form of the second name that Windows gives a file, such as PROGRA~1 or RUNOS~1.YAM.
var shortName = regexp.MustCompile(`~[0-9]+(\.[^.]{0,3})?$`)

// entryName returns the slash-separated path of an archive entry in the destination, or an error when
// the name does not lie in it.
func entryName(name string, windows bool) (string, error) {
	clean := name
	if windows {
		clean = strings.ReplaceAll(clean, `\`, "/")
	}
	outside := strings.HasPrefix(name, "/") || strings.HasPrefix(name, `\`)
	clean = path.Clean(clean)
	if outside || !filepath.IsLocal(filepath.FromSlash(clean)) {
		return "", fmt.Errorf("archive entry %q escapes destination", name)
	}
	if clean == "." {
		return clean, nil
	}
	for part := range strings.SplitSeq(clean, "/") {
		// Windows drops a dot or a space at the end, and reads a colon as a drive or a second stream.
		if windows && (strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ") || strings.Contains(part, ":")) {
			return "", fmt.Errorf("archive entry %q is not a file name on Windows", name)
		}
		if windows && utf8.RuneCountInString(part) <= 12 && shortName.MatchString(part) {
			return "", fmt.Errorf("archive entry %q can be the short name of another file on Windows", name)
		}
	}
	return clean, nil
}

// extraction is the state of one ExtractTarGz.
type extraction struct {
	root *os.Root
	skip map[string]bool
	// kept are the files and folders of skip that exist. The disk may know one by another name:
	// other capitals, or a second link.
	kept []fs.FileInfo
	// folders holds the folders that were looked at or made, and whether they are skipped.
	folders map[string]bool
	// leftOut names what runos deploy packs and this extraction does not write.
	leftOut map[string]bool
}

// isSkipped reports whether name, or a folder in it, is in skip or is config of an app, in any
// spelling. One that runos deploy packs, because it compares the exact spelling, goes into leftOut.
func (x *extraction) isSkipped(name string, isDir bool) bool {
	parts := strings.Split(name, "/")
	for i, part := range parts {
		dir := isDir || i < len(parts)-1
		above := strings.Join(parts[:i+1], "/")
		exact := x.skip[above] || deploy.IsAppConfig(part, dir)
		if !exact && !deploy.IsAppConfig(strings.ToLower(strings.ToUpper(part)), dir) && !x.skipsLike(above) {
			continue
		}
		if !exact && !deploy.IsHidden(above) {
			x.leftOut[above] = true
		}
		return true
	}
	return false
}

func (x *extraction) skipsLike(name string) bool {
	for skip := range x.skip {
		if strings.EqualFold(skip, name) {
			return true
		}
	}
	return false
}

func (x *extraction) isKept(info fs.FileInfo) bool {
	return slices.ContainsFunc(x.kept, func(kept fs.FileInfo) bool { return os.SameFile(kept, info) })
}

// folder makes a folder and the ones above it. It does not go through a link that is already on the
// disk. skipped is true when the folder is a skipped one.
func (x *extraction) folder(name string) (skipped bool, err error) {
	if skipped, done := x.folders[name]; done {
		return skipped, nil
	}
	if skipped, err = x.folder(path.Dir(name)); err != nil || skipped {
		return skipped, err
	}
	local := filepath.FromSlash(name)
	info, err := x.root.Lstat(local)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		err = x.root.Mkdir(local, 0755)
	case err != nil:
	case !info.IsDir():
		err = fmt.Errorf("%q in the target folder is a link or a file, not a folder; remove it and pull again", name)
	default:
		if git, gitErr := x.root.Lstat(filepath.FromSlash(path.Join(path.Dir(name), ".git"))); gitErr == nil && os.SameFile(git, info) {
			err = fmt.Errorf("%q belongs to a git repository and is not unpacked", name)
		}
		skipped = x.isKept(info)
	}
	if err != nil {
		return false, err
	}
	x.folders[name] = skipped
	return skipped, nil
}

// file writes one file. A link in its place is replaced, never written through.
func (x *extraction) file(name string, executable bool, content io.Reader) (written bool, err error) {
	if skipped, err := x.folder(path.Dir(name)); err != nil || skipped {
		return false, err
	}
	local := filepath.FromSlash(name)
	flags := os.O_WRONLY | os.O_CREATE | os.O_EXCL
	info, err := x.root.Lstat(local)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return false, err
	case info.Mode().IsRegular():
		if x.isKept(info) {
			return false, nil
		}
		flags = os.O_WRONLY | os.O_TRUNC
	case info.Mode()&fs.ModeSymlink != 0:
		if err := x.root.Remove(local); err != nil {
			return false, err
		}
	default:
		return false, fmt.Errorf("%q in the target folder is not a file", name)
	}
	mode := fs.FileMode(0644)
	if executable {
		mode = 0755
	}
	f, err := x.root.OpenFile(local, flags, mode)
	if err != nil {
		return false, err
	}
	if _, err := io.Copy(f, content); err != nil {
		f.Close()
		return false, err
	}
	return true, f.Close()
}

// PulledCodeSkipPaths is the canonical skip-set callers should pass to
// ExtractTarGz when pulling code into a per-app directory: anything the
// CLI writes there itself (config, secrets, overrides, sidecars) wins over
// the archive's stale copy. cid + appID are needed because the env files are
// named after them (.runos.<cid>.<id>.env). Both yaml leaf names are
// included so an archive made before multi-yaml support (when the leaf
// was always "runos.yaml") and one made after (potentially carrying
// the suffixed name) both round-trip without clobbering the freshly-
// pulled manifest.
func PulledCodeSkipPaths(cid, appID string) map[string]bool {
	return map[string]bool{
		"runos.yaml":                     true,
		SuffixedYAMLFilename(cid, appID): true,
		EnvFilename(cid, appID):          true,
		SecretEnvFilename(cid, appID):    true,
		SecretFilesDirname():             true,
		OverridesDirname():               true,

		SourceVersionFilename(cid, appID):     true,
		SourceFingerprintFilename(cid, appID): true,
		LegacySourceVersionFilename:           true,
	}
}
