package apps

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// makeTarGz builds a small in-memory gzipped tarball from a list of
// entries. Each entry's body is empty when nil.
type tarEntry struct {
	name     string
	body     []byte
	typeflag byte
	linkname string
	mode     int64
}

func makeTarGz(t *testing.T, entries []tarEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	gzw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gzw)
	for _, e := range entries {
		if e.typeflag == tar.TypeXGlobalHeader {
			if err := tw.WriteHeader(&tar.Header{Typeflag: e.typeflag, PAXRecords: map[string]string{"comment": "x"}}); err != nil {
				t.Fatal(err)
			}
			continue
		}
		hdr := &tar.Header{
			Name:     e.name,
			Mode:     e.mode,
			Size:     int64(len(e.body)),
			Typeflag: e.typeflag,
			Linkname: e.linkname,
		}
		if hdr.Mode == 0 {
			hdr.Mode = 0644
		}
		if hdr.Typeflag == 0 {
			hdr.Typeflag = tar.TypeReg
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatalf("write header %s: %v", e.name, err)
		}
		if len(e.body) > 0 {
			if _, err := tw.Write(e.body); err != nil {
				t.Fatalf("write body %s: %v", e.name, err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("tw close: %v", err)
	}
	if err := gzw.Close(); err != nil {
		t.Fatalf("gzw close: %v", err)
	}
	return buf.Bytes()
}

func unpack(t *testing.T, archive []byte, dest string, skip map[string]bool) (int, error) {
	t.Helper()
	written, _, err := unpackNaming(t, archive, dest, skip)
	return written, err
}

// unpackNaming also returns the entries that were left out and that runos deploy packs.
func unpackNaming(t *testing.T, archive []byte, dest string, skip map[string]bool) (int, []string, error) {
	t.Helper()
	root, err := os.OpenRoot(dest)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	return ExtractTarGz(bytes.NewReader(archive), root, skip)
}

func TestExtractTarGz_WritesRegularFiles(t *testing.T) {
	dest := t.TempDir()
	archive := makeTarGz(t, []tarEntry{
		{name: "src/main.go", body: []byte("package main\n")},
		{name: "Dockerfile", body: []byte("FROM alpine\n")},
	})

	written, err := unpack(t, archive, dest, nil)
	if err != nil {
		t.Fatalf("ExtractTarGz: %v", err)
	}
	if written != 2 {
		t.Errorf("written = %d, want 2", written)
	}
	for _, p := range []string{"src/main.go", "Dockerfile"} {
		if _, err := os.Stat(filepath.Join(dest, p)); err != nil {
			t.Errorf("expected %s to exist: %v", p, err)
		}
	}
}

func TestExtractTarGz_RejectsZipSlipPath(t *testing.T) {
	dest := t.TempDir()
	archive := makeTarGz(t, []tarEntry{
		{name: "../escape.txt", body: []byte("malicious")},
	})

	_, err := unpack(t, archive, dest, nil)
	if err == nil {
		t.Fatal("expected error for path traversal entry")
	}
	if !strings.Contains(err.Error(), "escapes destination") {
		t.Errorf("error should mention escape, got: %v", err)
	}
	// Confirm nothing was written outside dest.
	if _, err := os.Stat(filepath.Join(filepath.Dir(dest), "escape.txt")); !os.IsNotExist(err) {
		t.Errorf("escape.txt should not exist: %v", err)
	}
}

func TestExtractTarGz_SkipsConfigFiles(t *testing.T) {
	dest := t.TempDir()
	// Pre-write the would-be-clobbered config so we can verify the
	// extractor leaves it alone.
	keepBody := []byte("local-config")
	if err := os.WriteFile(filepath.Join(dest, "runos.yaml"), keepBody, 0644); err != nil {
		t.Fatalf("seed runos.yaml: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(dest, ".secret-files"), 0700); err != nil {
		t.Fatalf("seed secret dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dest, ".secret-files", "tls.key"), keepBody, 0600); err != nil {
		t.Fatalf("seed tls.key: %v", err)
	}

	archive := makeTarGz(t, []tarEntry{
		{name: "runos.yaml", body: []byte("archive-config")},
		{name: ".secret-files/tls.key", body: []byte("archive-secret")},
		{name: "src/main.go", body: []byte("package main\n")},
	})

	_, err := unpack(t, archive, dest, PulledCodeSkipPaths("k1", "ab12c"))
	if err != nil {
		t.Fatalf("ExtractTarGz: %v", err)
	}

	// Skipped: pulled config wins.
	got, _ := os.ReadFile(filepath.Join(dest, "runos.yaml"))
	if string(got) != "local-config" {
		t.Errorf("runos.yaml was overwritten, got %q", got)
	}
	got, _ = os.ReadFile(filepath.Join(dest, ".secret-files", "tls.key"))
	if string(got) != "local-config" {
		t.Errorf("secret file was overwritten, got %q", got)
	}
	// Source file outside the skip list extracted normally.
	got, _ = os.ReadFile(filepath.Join(dest, "src", "main.go"))
	if string(got) != "package main\n" {
		t.Errorf("src/main.go missing or wrong: %q", got)
	}
}

// runos deploy packs files and folders only, so a link in an archive ends the pull. Nothing goes on
// after it, and nothing appears beside the destination.
func TestExtractTarGz_TakesFilesAndFoldersOnly(t *testing.T) {
	for name, entries := range map[string][]tarEntry{
		"link to a file":         {{name: "entry", typeflag: tar.TypeSymlink, linkname: "src/main.go"}},
		"link to nothing":        {{name: "entry", typeflag: tar.TypeSymlink, linkname: "missing"}},
		"link upwards":           {{name: "entry", typeflag: tar.TypeSymlink, linkname: "../../../x"}},
		"link to a rooted path":  {{name: "entry", typeflag: tar.TypeSymlink, linkname: "/x"}},
		"link to a rooted path2": {{name: "entry", typeflag: tar.TypeSymlink, linkname: `\x`}},
		"device":                 {{name: "entry", typeflag: tar.TypeChar}},
		"hard link":              {{name: "entry", typeflag: tar.TypeLink, linkname: "src/main.go"}},
		"several links": {
			{name: "x/y/entry", typeflag: tar.TypeSymlink, linkname: "../.."},
			{name: "out", typeflag: tar.TypeSymlink, linkname: "x/y/entry/.."},
			{name: "out/late.txt", body: []byte("x")},
		},
	} {
		t.Run(name, func(t *testing.T) {
			parent, dest := destination(t)
			archive := makeTarGz(t, append([]tarEntry{{name: "src/main.go", body: []byte("package main\n")}}, entries...))
			_, err := unpack(t, archive, dest, nil)
			if err == nil || !strings.Contains(err.Error(), entries[0].name) {
				t.Errorf("want an error that names %q, got %v", entries[0].name, err)
			}
			if _, err := os.Lstat(filepath.Join(dest, filepath.FromSlash(entries[0].name))); !os.IsNotExist(err) {
				t.Errorf("the link was made: %v", err)
			}
			wantOnlyApp(t, parent)
		})
	}
}

func TestExtractTarGz_ALinkOnDiskIsNotFollowed(t *testing.T) {
	t.Run("on the way to a file", func(t *testing.T) {
		parent, dest := destination(t)
		makeLink(t, "..", filepath.Join(dest, "src"))
		_, err := unpack(t, makeTarGz(t, []tarEntry{{name: "src/main.go", body: []byte("x")}}), dest, nil)
		if err == nil || !strings.Contains(err.Error(), "src") {
			t.Errorf("want an error that names src, got %v", err)
		}
		wantOnlyApp(t, parent)
	})
	t.Run("inside the destination too", func(t *testing.T) {
		_, dest := destination(t)
		if err := os.Mkdir(filepath.Join(dest, "other"), 0755); err != nil {
			t.Fatal(err)
		}
		makeLink(t, "other", filepath.Join(dest, "src"))
		if _, err := unpack(t, makeTarGz(t, []tarEntry{{name: "src/main.go", body: []byte("x")}}), dest, nil); err == nil {
			t.Error("want an error")
		}
		if _, err := os.Lstat(filepath.Join(dest, "other", "main.go")); !os.IsNotExist(err) {
			t.Errorf("a file was written through the link: %v", err)
		}
	})
	t.Run("in the place of a file", func(t *testing.T) {
		parent, dest := destination(t)
		beside := filepath.Join(parent, "beside.txt")
		if err := os.WriteFile(beside, []byte("mine"), 0644); err != nil {
			t.Fatal(err)
		}
		makeLink(t, beside, filepath.Join(dest, "main.go"))
		if _, err := unpack(t, makeTarGz(t, []tarEntry{{name: "main.go", body: []byte("new")}}), dest, nil); err != nil {
			t.Fatal(err)
		}
		if got, _ := os.ReadFile(beside); string(got) != "mine" {
			t.Errorf("the file behind the link holds %q", got)
		}
		if info, err := os.Lstat(filepath.Join(dest, "main.go")); err != nil || !info.Mode().IsRegular() {
			t.Errorf("want a plain file in the place of the link, got %v, %v", info, err)
		}
	})
}

// The disk of macOS and Windows sees no difference between capitals and small letters.
func TestExtractTarGz_KeepsTheFilesOfThePullInAnySpelling(t *testing.T) {
	skip := PulledCodeSkipPaths("k1", "ab12c")
	for _, name := range []string{
		"RunOS.yaml", "RUNOS.K1.AB12C.YAML", ".Runos.k1.ab12c.ENV", ".Secret-Files/tls.key", "Overrides/x.yaml",
		".runos.k1.ab12c.source-version", ".runos.k1.ab12c.source-fingerprint", ".runos-source-version",
	} {
		dest := t.TempDir()
		written, err := unpack(t, makeTarGz(t, []tarEntry{{name: name, body: []byte("x")}}), dest, skip)
		if err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if _, err := os.Lstat(filepath.Join(dest, filepath.FromSlash(name))); written != 0 || !os.IsNotExist(err) {
			t.Errorf("%s was written", name)
		}
	}
}

// runos deploy packs no hidden file.
func TestExtractTarGz_TakesNoHiddenFile(t *testing.T) {
	for _, name := range []string{".git/config", ".GIT/hooks/x", "sub/.Git/config", ".git", ".gitignore", ".npmrc", "sub/.x/y", ".x/.dockerignore"} {
		dest := t.TempDir()
		_, err := unpack(t, makeTarGz(t, []tarEntry{{name: name, body: []byte("x")}}), dest, nil)
		if err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("want an error that names %s, got %v", name, err)
		}
		if left, _ := os.ReadDir(dest); len(left) != 0 && left[0].Name() != "sub" {
			t.Errorf("%s: something was written: %v", name, left)
		}
	}
}

func TestExtractTarGz_NamesStartInTheDestination(t *testing.T) {
	for _, name := range []string{"/x", `\x`, "//x", "../x", "a/../../x", ".."} {
		parent, dest := destination(t)
		if _, err := unpack(t, makeTarGz(t, []tarEntry{{name: name, body: []byte("x")}}), dest, nil); err == nil {
			t.Errorf("%s: want an error", name)
		}
		if left, _ := os.ReadDir(dest); len(left) != 0 {
			t.Errorf("%s: something was written: %v", name, left)
		}
		wantOnlyApp(t, parent)
	}
}

func TestEntryName(t *testing.T) {
	for _, c := range []struct{ name, want, wantWindows string }{
		{"src/main.go", "src/main.go", "src/main.go"},
		{"./src//main.go", "src/main.go", "src/main.go"},
		{"./", ".", "."},
		{"..notes", "..notes", "..notes"},
		{".gitignore", ".gitignore", ".gitignore"},
		{`src\main.go`, `src\main.go`, "src/main.go"},
		{"/x", "", ""},
		{`\x`, "", ""},
		{"..", "", ""},
		{"a/../../x", "", ""},
		{`a\..\..\x`, `a\..\..\x`, ""},
		{"C:x", "C:x", ""},
		{"C:/x", "C:/x", ""},
		{"x.txt:more", "x.txt:more", ""},
		{"runos.yaml.", "runos.yaml.", ""},
		{"src /x", "src /x", ""},
		{"GIT~1", "GIT~1", ""},
		{"src/npmrc~12/x", "src/npmrc~12/x", ""},
		{"RUNOS~1.YAM", "RUNOS~1.YAM", ""},
		{"ÄÖÜ~1.TXT", "ÄÖÜ~1.TXT", ""},
		{"main.go~", "main.go~", "main.go~"},
		{"a~1b.txt", "a~1b.txt", "a~1b.txt"},
		{"x~1.json", "x~1.json", "x~1.json"},
		{"a-longer-name~1.txt", "a-longer-name~1.txt", "a-longer-name~1.txt"},
	} {
		for windows, want := range map[bool]string{false: c.want, true: c.wantWindows} {
			if !windows && runtime.GOOS == "windows" {
				continue // the rules of the other systems are looked at there
			}
			got, err := entryName(c.name, windows)
			if got != want || (err == nil) != (want != "") {
				t.Errorf("entryName(%q, windows %v) = %q, %v, want %q", c.name, windows, got, err, want)
			}
		}
	}
}

// A second link is another name for the same file.
func TestExtractTarGz_KeepsAFileOfThePullUnderAnotherName(t *testing.T) {
	dest := t.TempDir()
	mine := filepath.Join(dest, "runos.yaml")
	if err := os.WriteFile(mine, []byte("mine"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(mine, filepath.Join(dest, "second.txt")); err != nil {
		t.Fatal(err)
	}
	written, err := unpack(t, makeTarGz(t, []tarEntry{{name: "second.txt", body: []byte("x")}}), dest, PulledCodeSkipPaths("k1", "ab12c"))
	if got, _ := os.ReadFile(mine); err != nil || written != 0 || string(got) != "mine" {
		t.Errorf("written %d, %v, runos.yaml holds %q", written, err, got)
	}
}

// A project can hold several apps, and the archive of one brings no config for another. runos deploy
// packs none, so an entry that it does pack is named: in other capitals, or below a folder in them.
func TestExtractTarGz_LeavesOutTheConfigOfEveryApp(t *testing.T) {
	for _, c := range []struct{ name, leftOut string }{
		{"runos.k1.app02/runos.yaml", ""},
		{"runos.k1.app02/notes/own.conf", ""},
		{"runos.k2.app02.yaml", ""},
		{"runos.k2.app02.yml.bak", ""},
		{"runos.k2.app02.config.env", ""},
		{"runos.service.k1.db01.yaml", ""},
		{"services/x/runos.yaml", ""},
		{"overrides/x.yaml", ""},
		{"RUNOS.K2.app02.yaml", "RUNOS.K2.app02.yaml"},
		{"services/x/RunOS.yaml", "services/x/RunOS.yaml"},
		{"runo\u017f.yaml", "runo\u017f.yaml"}, // macOS reads the long s as an s
		{"sub/Runos.k1.app02/deep/x.yaml", "sub/Runos.k1.app02"},
		{"Overrides/x.yaml", "Overrides"},
		{"src/Icon\r", "src/Icon\r"},
		{"\x1b[2Jx/y.txt", "\x1b[2Jx/y.txt"},
	} {
		dest := t.TempDir()
		archive := makeTarGz(t, []tarEntry{{name: c.name, body: []byte("x")}, {name: c.name, body: []byte("x")}, {name: "main.go", body: []byte("x")}})
		written, leftOut, err := unpackNaming(t, archive, dest, PulledCodeSkipPaths("k1", "app01"))
		if err != nil || written != 1 {
			t.Errorf("%q: written %d, %v, want main.go only", c.name, written, err)
		}
		if got := strings.Join(leftOut, "|"); got != c.leftOut {
			t.Errorf("%q: named %q, want %q", c.name, got, c.leftOut)
		}
		if left, _ := os.ReadDir(dest); c.leftOut == "" && !strings.Contains(c.name, "services/") && len(left) != 1 {
			t.Errorf("%q: something else was written: %v", c.name, left)
		}
	}

	dest := t.TempDir()
	code := []string{"runos.go", "myrunos.yaml", "src/runos.d", "src/overrides/x.yaml", "runos/main.go"}
	var entries []tarEntry
	for _, name := range code {
		entries = append(entries, tarEntry{name: name, body: []byte("x")})
	}
	if written, leftOut, err := unpackNaming(t, makeTarGz(t, entries), dest, PulledCodeSkipPaths("k1", "app01")); err != nil || written != len(code) || len(leftOut) != 0 {
		t.Errorf("code with such a name: written %d of %d, left out %v, %v", written, len(code), leftOut, err)
	}
}

func TestExtractTarGz_ReplacesAnOlderPull(t *testing.T) {
	dest := t.TempDir()
	for range 2 {
		archive := makeTarGz(t, []tarEntry{
			{typeflag: tar.TypeXGlobalHeader},
			{name: "./", typeflag: tar.TypeDir, mode: 0755},
			{name: "empty", typeflag: tar.TypeDir, mode: 0755},
			{name: "run.sh", body: []byte("#!/bin/sh\n"), mode: 0755},
			{name: "src", typeflag: tar.TypeDir, mode: 0755},
			{name: "src/deep/main.go", body: []byte("package main\n")},
			{name: ".dockerignore", body: []byte("x\n")},
			{name: "src/.dockerignore", body: []byte("x\n")},
		})
		written, err := unpack(t, archive, dest, PulledCodeSkipPaths("k1", "ab12c"))
		if err != nil || written != 4 {
			t.Fatalf("written = %d, %v, want 4", written, err)
		}
		if got, _ := os.ReadFile(filepath.Join(dest, "src", "deep", "main.go")); string(got) != "package main\n" {
			t.Errorf("main.go holds %q", got)
		}
		if info, err := os.Stat(filepath.Join(dest, "empty")); err != nil || !info.IsDir() {
			t.Errorf("the empty folder is missing: %v", err)
		}
		if info, err := os.Stat(filepath.Join(dest, "run.sh")); err != nil || (runtime.GOOS != "windows" && info.Mode()&0o100 == 0) {
			t.Errorf("run.sh cannot be started: %v, %v", info, err)
		}
		// The second round replaces a longer file.
		if err := os.WriteFile(filepath.Join(dest, "src", "deep", "main.go"), []byte("package main // an older, longer text\n"), 0644); err != nil {
			t.Fatal(err)
		}
	}
}

// destination returns a folder "app" and the folder around it, which holds nothing else.
func destination(t *testing.T) (parent, dest string) {
	t.Helper()
	parent = t.TempDir()
	dest = filepath.Join(parent, "app")
	if err := os.Mkdir(dest, 0755); err != nil {
		t.Fatal(err)
	}
	return parent, dest
}

func wantOnlyApp(t *testing.T, parent string) {
	t.Helper()
	left, err := os.ReadDir(parent)
	if err != nil || len(left) != 1 || left[0].Name() != "app" {
		t.Errorf("something was written beside the destination: %v, %v", left, err)
	}
}

func makeLink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("this Windows user may not make a link: %v", err)
		}
		t.Fatal(err)
	}
}
