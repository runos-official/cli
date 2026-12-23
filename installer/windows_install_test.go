package installer

import (
	"archive/zip"
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The Windows installer in a real PowerShell, against the same fake world as cli-install.sh. The archive,
// its digest, the unpacking and the files are real. Stand-ins answer for the downloads and for gh.
// PowerShell on Linux is not Windows PowerShell 5.1: see the comment on asOnWindows for what differs.

// newRunos is what the archive holds. The installer runs it at the end, to print the version.
const newRunos = "#!/bin/sh\necho v1.22.3\n"

// asOnWindows gives the script the commands and the start that it has on Windows: `irm ... | iex` in a
// window that stays open. It cannot show how Windows PowerShell hands over the stderr of gh,
// that a running runos.exe cannot be replaced, or the user's Path.
const asOnWindows = `
function Note($uri, $redirects) { Add-Content "$env:WORK/downloads.log" "$uri redirects=$redirects" }
function Invoke-RestMethod { param($Uri, $TimeoutSec, $MaximumRedirection)
    Note $Uri $MaximumRedirection
    [pscustomobject]@{ version = "v1.22.3" }
}
function Invoke-WebRequest { param($Uri, $OutFile, [switch]$UseBasicParsing, $TimeoutSec, $MaximumRedirection)
    Note $Uri $MaximumRedirection
    if ($OutFile) { [IO.File]::Copy("$env:WORK/archive.zip", $OutFile.Replace("\", "/"), $true); return }
    [pscustomobject]@{ Content = (Get-FileHash "$env:WORK/archive.zip" -Algorithm SHA256).Hash.ToLower() }
}
if ($env:DISK_FULL) {
    function Copy-Item { param($Path, $Destination, [switch]$Force)
        [IO.File]::WriteAllText($Destination.Replace("\", "/"), "half")
        throw "There is not enough space on the disk."
    }
}
try { Invoke-Expression (Get-Content -Raw $env:SCRIPT) } catch { Write-Host "error: $_"; Write-Host "the window is still open"; exit 1 }
Write-Host "GH_HOST is $env:GH_HOST, errors: $ErrorActionPreference"
exit 0
`

// powershell finds PowerShell. The runners of GitHub have it, so there a missing one is a failure.
func powershell(t *testing.T) string {
	t.Helper()
	pwsh, err := exec.LookPath("pwsh")
	if err != nil {
		if os.Getenv("GITHUB_ACTIONS") != "" {
			t.Fatal("PowerShell (pwsh) is not installed: the check of the Windows installer must run in CI")
		}
		t.Skip("PowerShell (pwsh) is not installed")
	}
	return pwsh
}

// installOnWindows runs cli-install.ps1. It returns the exit code, the output and the folder of the world.
func (w world) installOnWindows(t *testing.T) (int, string, string) {
	t.Helper()
	pwsh := powershell(t)
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash is not installed")
	}
	cat, err := exec.LookPath("cat")
	if err != nil {
		t.Skip("cat is not installed")
	}
	dir := t.TempDir()
	write := func(name, body string, mode os.FileMode) {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), mode); err != nil {
			t.Fatal(err)
		}
	}
	write("bin/README", "the only commands of this world", 0o600)
	if err := os.Symlink(cat, filepath.Join(dir, "bin", "cat")); err != nil {
		t.Fatal(err)
	}
	if !w.noGh {
		write("bin/gh", "#!"+bash+"\n"+ghStandIn+"\n", 0o755)
	}
	write("gh.out", w.ghOutput, 0o600)
	write("world.ps1", asOnWindows, 0o600)
	if w.oldRunos != "" {
		write("RunOS/bin/runos.exe", w.oldRunos, 0o755)
	}

	var archive bytes.Buffer
	zipped := zip.NewWriter(&archive)
	header := &zip.FileHeader{Name: "runos.exe", Method: zip.Deflate}
	header.SetMode(0o755)
	file, err := zipped.CreateHeader(header)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write([]byte(newRunos)); err != nil {
		t.Fatal(err)
	}
	if err := zipped.Close(); err != nil {
		t.Fatal(err)
	}
	write("archive.zip", archive.String(), 0o600)

	script, err := filepath.Abs("cli-install.ps1")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(pwsh, "-NoProfile", "-NonInteractive", "-File", filepath.Join(dir, "world.ps1"))
	cmd.Env = []string{"PATH=" + filepath.Join(dir, "bin"), "WORK=" + dir, "HOME=" + dir, "TEMP=" + dir, "TMPDIR=" + dir,
		"LOCALAPPDATA=" + dir, "SCRIPT=" + script, "GH_EXIT=" + w.ghExit, "GH_HOST=ghe.example.com", "BROKEN_GH=" + w.brokenGh,
		"DOTNET_SYSTEM_GLOBALIZATION_INVARIANT=1", "POWERSHELL_TELEMETRY_OPTOUT=1", "NO_COLOR=1"}
	if w.diskFull {
		cmd.Env = append(cmd.Env, "DISK_FULL=1")
	}
	if w.oldGh {
		cmd.Env = append(cmd.Env, "OLD_GH=1")
	}
	out, err := cmd.CombinedOutput()
	code := 0
	if exitErr, ok := err.(*exec.ExitError); ok {
		code = exitErr.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return code, string(out), dir
}

// windowsRunos reads the installed runos.exe, and says how many files the install folder has.
func windowsRunos(dir string) (string, int) {
	folder := filepath.Join(dir, "RunOS", "bin")
	content, _ := os.ReadFile(filepath.Join(folder, "runos.exe"))
	files, _ := os.ReadDir(folder)
	return string(content), len(files)
}

// TestTheWindowsInstallerNeedsAYesToo: the same rule and the same answers of gh as for cli-install.sh.
func TestTheWindowsInstallerNeedsAYesToo(t *testing.T) {
	for name, w := range noYes() {
		t.Run("stops: "+name, func(t *testing.T) {
			t.Parallel() // PowerShell needs seconds to start
			code, out, dir := w.installOnWindows(t)
			got, files := windowsRunos(dir)
			if code != 1 || got != "" || files != 0 || !strings.Contains(out, "Installation aborted") || !strings.Contains(out, whatToDo) {
				t.Errorf("exit %d, runos.exe %q, want exit 1, nothing installed and what to do\n%.900s", code, got, out)
			}
			if !strings.Contains(out, "the window is still open") {
				t.Errorf("the script closed the window, so nobody can read why it stopped")
			}
		})
	}
	for name, w := range notRun {
		t.Run("goes on: "+name, func(t *testing.T) {
			t.Parallel() // PowerShell needs seconds to start
			code, out, dir := w.installOnWindows(t)
			got, files := windowsRunos(dir)
			if code != 0 || got != newRunos || files != 1 || !strings.Contains(out, "Signature verification skipped") {
				t.Errorf("exit %d, runos.exe %q, %d files, want an install with a warning\n%.900s", code, got, files, out)
			}
		})
	}
	code, out, dir := world{ghExit: "0", ghOutput: verified}.installOnWindows(t)
	if got, _ := windowsRunos(dir); code != 0 || got != newRunos || !strings.Contains(out, "Verified build-provenance attestation signature") {
		t.Errorf("a valid signature: exit %d, runos.exe %q\n%s", code, got, out)
	}
	if !strings.Contains(out, "GH_HOST is ghe.example.com, errors: Continue") {
		t.Errorf("the installer runs in the user's session and must leave its settings as they were\n%s", out)
	}
}

// TestAFullDiskKeepsTheOldBinaryOnWindows: as TestAFullDiskKeepsTheOldBinary.
func TestAFullDiskKeepsTheOldBinaryOnWindows(t *testing.T) {
	for old, want := range map[string]int{"": 0, "the old runos": 1} {
		code, out, dir := world{noGh: true, diskFull: true, oldRunos: old}.installOnWindows(t)
		if got, files := windowsRunos(dir); code != 1 || got != old || files != want || !strings.Contains(out, "Installation aborted") {
			t.Errorf("old %q: exit %d, runos.exe %q, %d files, want exit 1 and all as before\n%s", old, code, got, files, out)
		}
	}
	code, out, dir := world{noGh: true, oldRunos: "the old runos"}.installOnWindows(t)
	if got, files := windowsRunos(dir); code != 0 || got != newRunos || files != 1 {
		t.Errorf("a new binary over an old one: exit %d, runos.exe %q, %d files\n%s", code, got, files, out)
	}
}

// TestTheWindowsInstallerTakesTheDigestFromTheRegistryItself: Windows PowerShell follows a redirect from
// https to http, so the pointer and the digest allow none. GitHub redirects the archive, and the digest
// guards that one.
func TestTheWindowsInstallerTakesTheDigestFromTheRegistryItself(t *testing.T) {
	_, out, dir := world{noGh: true}.installOnWindows(t)
	raw, _ := os.ReadFile(filepath.Join(dir, "downloads.log"))
	calls := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(calls) != 3 {
		t.Fatalf("%d downloads, want the pointer, the digest and the archive: %q\n%s", len(calls), calls, out)
	}
	for _, call := range calls[:2] {
		if !strings.HasSuffix(strings.TrimSpace(call), "redirects=0") {
			t.Errorf("%s: can follow a redirect", call)
		}
	}
}

// TestAWindowsScriptThatIsCutOffIsAnError: as TestAScriptThatIsCutOffIsAnError. PowerShell reads a whole
// script before it runs a line, so it is enough that no part of the script can be read as a script.
func TestAWindowsScriptThatIsCutOffIsAnError(t *testing.T) {
	cmd := exec.Command(powershell(t), "-NoProfile", "-NonInteractive", "-Command", `
$script = (Get-Content -Raw cli-install.ps1).TrimEnd()
[void][scriptblock]::Create($script)
for ($cut = 3; $cut -lt $script.Length; $cut += 97) {
    try { [void][scriptblock]::Create($script.Substring(0, $cut)) } catch { continue }
    Write-Output "cut after $cut of $($script.Length) characters: a complete script"; exit 1
}
Write-Output "every cut is refused"`)
	if out, err := cmd.CombinedOutput(); err != nil || !strings.Contains(string(out), "every cut is refused") {
		t.Errorf("%v\n%s", err, out)
	}
}

// TestTheDigestLineSaysWhatWasChecked: before gh answers, only the digest was compared.
func TestTheDigestLineSaysWhatWasChecked(t *testing.T) {
	for _, name := range []string{"cli-install.sh", "cli-install.ps1"} {
		raw, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if body := string(raw); strings.Contains(body, "Verified build provenance (") || !strings.Contains(body, "Verified digest (sha256 matches the validated registry).") {
			t.Errorf("%s: the line after the digest check must speak of the digest only", name)
		}
	}
}
