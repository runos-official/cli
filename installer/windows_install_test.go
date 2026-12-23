package installer

import (
	"archive/zip"
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// The Windows installer in a real PowerShell, against the same fake world as cli-install.sh. The archive,
// its digest, the unpacking and the files are real. Stand-ins answer for the downloads and for gh.
// On Linux and macOS it is PowerShell 7. The CI job on Windows runs them in Windows PowerShell 5.1, which
// most customers have: it hands over the stderr of a program and its arguments in another way.
// PowerShell needs seconds to start, so the tests run side by side.

// TestMain lets the test binary play the programs that the installer starts, so that they are real
// programs on Windows too: gh, and a runos that still runs.
func TestMain(m *testing.M) {
	switch strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe") {
	case "gh":
		notePid()
		os.Exit(playGh())
	case "runos":
		if slices.Equal(os.Args[1:], []string{"version"}) {
			notePid()
			fmt.Println("v1.22.3")
			os.Exit(0)
		}
		time.Sleep(10 * time.Minute) // until the test ends it
		os.Exit(0)
	}
	code := m.Run()
	if err := removeGh(); err != nil && code == 0 {
		fmt.Fprintln(os.Stderr, "a stand-in for gh still runs:", err)
		code = 1
	}
	os.Exit(code)
}

// notePid writes down which programs the installer started, see stillRuns.
func notePid() {
	file, err := os.OpenFile(filepath.Join(os.Getenv("WORK"), "pids"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err == nil {
		_, err = fmt.Fprintln(file, os.Getpid())
		_ = file.Close()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// stillRuns gives the programs that the installer started and that go on after it. None may: it would keep
// a file in the folder of the user in use. It also says how many there were.
func stillRuns(dir string) (alive []int, started int) {
	raw, _ := os.ReadFile(filepath.Join(dir, "pids"))
	for _, word := range strings.Fields(string(raw)) {
		pid, _ := strconv.Atoi(word)
		if started++; pidRuns(pid) {
			alive = append(alive, pid)
		}
	}
	return alive, started
}

// ghFolder holds the stand-in for gh, one for all tests. It is a copy: Windows deletes no other name of a
// program that runs, and the test program runs.
var ghFolder = sync.OnceValues(func() (string, error) {
	dir, err := os.MkdirTemp("", "installer-gh")
	if err != nil {
		return "", err
	}
	name := "gh"
	if runtime.GOOS == "windows" {
		name = "gh.exe"
	}
	body, err := testProgram()
	if err != nil {
		return "", err
	}
	ghMade = dir
	return dir, os.WriteFile(filepath.Join(dir, name), body, 0o755)
})

var ghMade string

func removeGh() error {
	if ghMade == "" {
		return nil
	}
	return removeSoon(ghMade)
}

// removeSoon removes a folder. A virus scanner can hold a new program for some seconds.
func removeSoon(dir string) error {
	for end := time.Now().Add(30 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		if err := os.RemoveAll(dir); err == nil || time.Now().After(end) {
			return err
		}
	}
}

func testProgram() ([]byte, error) {
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	return os.ReadFile(self)
}

// ghQuestion is what the installer must ask gh, after the path of the archive.
var ghQuestion = []string{"--format", "json", "--repo", "runos-official/cli",
	"--cert-identity-regex", `^https://github\.com/runos-official/cli/\.github/workflows/[^@]+@.+$`,
	"--cert-oidc-issuer", "https://token.actions.githubusercontent.com"}

// playGh is ghStandIn as a program. It also refuses arguments that arrive changed.
func playGh() int {
	args := os.Args[1:]
	refuse := func(text string) int {
		fmt.Fprintln(os.Stderr, text)
		return 1
	}
	switch {
	case os.Getenv("OLD_GH") != "":
		return refuse(`unknown command "attestation" for "gh"`)
	case os.Getenv("BROKEN_GH") != "":
		return refuse(os.Getenv("BROKEN_GH"))
	case slices.Contains(args, "--help"):
		return 0
	case os.Getenv("GH_HOST") != "github.com":
		return refuse("An unsupported host was detected.")
	case len(args) < 3 || !slices.Equal(args[:2], []string{"attestation", "verify"}) || !slices.Equal(args[3:], ghQuestion):
		return refuse(fmt.Sprintf("the arguments arrived changed: %q", args))
	}
	answer, err := os.ReadFile(filepath.Join(os.Getenv("WORK"), "gh.out"))
	if err != nil {
		return refuse(err.Error())
	}
	code, err := strconv.Atoi(os.Getenv("GH_EXIT"))
	if err != nil {
		return refuse(err.Error())
	}
	if code == 0 {
		_, _ = os.Stdout.Write(answer)
	} else {
		_, _ = os.Stderr.Write(answer)
	}
	return code
}

// newRunos is what the archive holds. The installer runs it at the end, to print the version.
const newRunos = "#!/bin/sh\necho v1.22.3\n"

// newDriver is wintun.dll in the archive. The VPN of the CLI needs it beside runos.exe.
const newDriver = "the driver of the VPN\n"

// asOnWindows gives the script the commands and the start that it has on Windows: `irm ... | iex` in a
// window that stays open.
const asOnWindows = `
function Note($uri, $redirects, $seconds) {
    Add-Content "$env:WORK/downloads.log" "$uri redirects=$redirects seconds=$seconds"
    if ($env:NO_DOWNLOAD -and "$uri".EndsWith($env:NO_DOWNLOAD)) {
        if (-not $env:NOT_FOUND) { throw "The remote name could not be resolved" }
        $missing = New-Object System.Exception "The remote server returned an error: (404) Not Found."
        $missing | Add-Member -NotePropertyName Response -NotePropertyValue ([pscustomobject]@{ StatusCode = [System.Net.HttpStatusCode]::NotFound })
        throw $missing
    }
}
function Invoke-RestMethod { param($Uri, $TimeoutSec, $MaximumRedirection)
    Note $Uri $MaximumRedirection $TimeoutSec
    [pscustomobject]@{ version = "v1.22.3" }
}
function Invoke-WebRequest { param($Uri, $OutFile, [switch]$UseBasicParsing, $TimeoutSec, $OperationTimeoutSeconds, $MaximumRedirection)
    Note $Uri $MaximumRedirection "$TimeoutSec,$OperationTimeoutSeconds"
    if ($OutFile) { [IO.File]::Copy("$env:WORK/archive.zip", $OutFile.Replace("\", "/"), $true); return }
    [pscustomobject]@{ Content = (Get-FileHash "$env:WORK/archive.zip" -Algorithm SHA256).Hash.ToLower() }
}
if ($env:DISK_FULL) {
    function Copy-Item { param($Path, $Destination, [switch]$Force)
        [IO.File]::WriteAllText($Destination.Replace("\", "/"), "half")
        throw "There is not enough space on the disk."
    }
}
# A program such as a virus scanner can hold a file for a moment, and then a move of it fails.
#   away: runos.exe cannot go away. new: the new one cannot take its place. all: the old one cannot go back either.
if ($env:MOVE_FAILS) {
    function Move-Item { [CmdletBinding()] param($LiteralPath, $Destination)
        $from = Split-Path $LiteralPath -Leaf; $to = Split-Path $Destination -Leaf
        $fails = switch ($env:MOVE_FAILS) {
            "away" { $from -eq "runos.exe" }
            "new" { $to -eq "runos.exe" -and $from -like "*.new" }
            "all" { $to -eq "runos.exe" }
        }
        if ($fails) { throw "The process cannot access the file" }
        Microsoft.PowerShell.Management\Move-Item -LiteralPath $LiteralPath -Destination $Destination
    }
}
try { Invoke-Expression (Get-Content -Raw $env:SCRIPT) } catch { Write-Host "error: $_"; Write-Host "the window is still open"; exit 1 }
Write-Host "GH_HOST is $env:GH_HOST, errors: $ErrorActionPreference"
exit 0
`

// powershell finds PowerShell. The runners of GitHub have it, so there a missing one is a failure.
func powershell(t *testing.T) string {
	t.Helper()
	name := "pwsh"
	if runtime.GOOS == "windows" {
		name = "powershell" // Windows PowerShell 5.1
		if os.Getenv("GITHUB_ACTIONS") == "" {
			t.Skip("the installer adds a folder to the Path of the user, so this runs only on a machine of CI")
		}
	}
	path, err := exec.LookPath(name)
	if err != nil {
		if os.Getenv("GITHUB_ACTIONS") != "" {
			t.Fatalf("PowerShell (%s) is not installed: the check of the Windows installer must run in CI", name)
		}
		t.Skipf("PowerShell (%s) is not installed", name)
	}
	return path
}

// powershellEnv is a clean environment with only the given folder and those of Windows in the PATH. A
// PSModulePath of PowerShell 7 would give Windows PowerShell the wrong modules, so it is left out.
func powershellEnv(bin string, more ...string) []string {
	path := bin
	env := []string{"NO_COLOR=1", "DOTNET_SYSTEM_GLOBALIZATION_INVARIANT=1", "POWERSHELL_TELEMETRY_OPTOUT=1"}
	if root := os.Getenv("SystemRoot"); root != "" {
		path = strings.Join([]string{bin, filepath.Join(root, "System32"), root}, string(os.PathListSeparator))
		for _, name := range []string{"SystemRoot", "SystemDrive", "ComSpec", "PATHEXT", "USERPROFILE", "ProgramFiles", "ProgramData", "APPDATA", "PROCESSOR_ARCHITECTURE"} {
			env = append(env, name+"="+os.Getenv(name))
		}
	}
	return append(append(env, "PATH="+path), more...)
}

// has looks for a text, also when PowerShell broke the line that holds it.
func has(out, text string) bool {
	return strings.Contains(strings.NewReplacer("\r", "", "\n", "").Replace(out), text)
}

// installOnWindows runs cli-install.ps1. It returns the exit code, the output and the folder of the world.
func (w world) installOnWindows(t *testing.T) (int, string, string) {
	t.Helper()
	dir := t.TempDir()
	return w.installOnWindowsIn(t, dir)
}

func (w world) installOnWindowsIn(t *testing.T, dir string) (int, string, string) {
	t.Helper()
	shell := powershell(t)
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
	path := filepath.Join(dir, "bin")
	if !w.noGh {
		var err error
		if path, err = ghFolder(); err != nil {
			t.Fatal(err)
		}
	}
	write("gh.out", w.ghOutput, 0o600)
	write("world.ps1", asOnWindows, 0o600)
	if w.oldRunos != "" {
		write("RunOS/bin/runos.exe", w.oldRunos, 0o755)
	}

	var archive bytes.Buffer
	zipped := zip.NewWriter(&archive)
	content := map[string]string{"runos.exe": w.newProgram(t), "wintun.dll": newDriver, "LICENSE.wintun.txt": "a licence"}
	if w.noDriver {
		delete(content, "wintun.dll")
	}
	for name, body := range content {
		header := &zip.FileHeader{Name: name, Method: zip.Deflate}
		header.SetMode(0o755)
		file, err := zipped.CreateHeader(header)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := file.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zipped.Close(); err != nil {
		t.Fatal(err)
	}
	write("archive.zip", archive.String(), 0o600)

	script, err := filepath.Abs("cli-install.ps1")
	if err != nil {
		t.Fatal(err)
	}
	args := []string{"-NoProfile", "-NonInteractive", "-File", filepath.Join(dir, "world.ps1")}
	if runtime.GOOS == "windows" {
		args = append([]string{"-ExecutionPolicy", "Bypass"}, args...)
	}
	cmd := exec.Command(shell, args...)
	cmd.Env = powershellEnv(path, "WORK="+dir, "HOME="+dir, "TEMP="+dir, "TMP="+dir, "TMPDIR="+dir,
		"LOCALAPPDATA="+dir, "SCRIPT="+script, "GH_EXIT="+w.ghExit, "GH_HOST=ghe.example.com", "BROKEN_GH="+w.brokenGh)
	if w.diskFull {
		cmd.Env = append(cmd.Env, "DISK_FULL=1")
	}
	if w.oldGh {
		cmd.Env = append(cmd.Env, "OLD_GH=1")
	}
	if w.noDownload != "" {
		cmd.Env = append(cmd.Env, "NO_DOWNLOAD="+w.noDownload)
	}
	if w.notFound {
		cmd.Env = append(cmd.Env, "NOT_FOUND=1")
	}
	if w.release != "" {
		cmd.Env = append(cmd.Env, "RUNOS_VERSION="+w.release)
	}
	if w.moveFails != "" {
		cmd.Env = append(cmd.Env, "MOVE_FAILS="+w.moveFails)
	}
	out, err := cmd.CombinedOutput()
	code := 0
	if exitErr, ok := err.(*exec.ExitError); ok {
		code = exitErr.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	alive, started := stillRuns(dir)
	if len(alive) != 0 || (started == 0) != (w.noGh && !w.realRunos) {
		t.Errorf("the installer started %d programs, and %v still run after it", started, alive)
	}
	return code, string(out), dir
}

// newProgram is the new runos.exe: a text, or a program that runs, a little different from the old one.
func (w world) newProgram(t *testing.T) string {
	if !w.realRunos {
		return newRunos
	}
	body, err := testProgram()
	if err != nil {
		t.Fatal(err)
	}
	return string(body) + "new"
}

// complete is the install folder after an install.
const complete = "runos.exe wintun.dll"

// windowsRunos reads the installed runos.exe, and names the files of the install folder.
func windowsRunos(dir string) (string, string) {
	folder := filepath.Join(dir, "RunOS", "bin")
	content, _ := os.ReadFile(filepath.Join(folder, "runos.exe"))
	entries, _ := os.ReadDir(folder)
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return string(content), strings.Join(names, " ")
}

// TestTheWindowsInstallerNeedsAYesToo: the same rule and the same answers of gh as for cli-install.sh.
func TestTheWindowsInstallerNeedsAYesToo(t *testing.T) {
	t.Parallel()
	for name, w := range noYes() {
		t.Run("stops: "+name, func(t *testing.T) {
			t.Parallel()
			code, out, dir := w.installOnWindows(t)
			got, files := windowsRunos(dir)
			if code != 1 || got != "" || files != "" || !has(out, "Installation aborted") || !has(out, whatToDo) {
				t.Errorf("exit %d, runos.exe %q, want exit 1, nothing installed and what to do\n%.900s", code, got, out)
			}
			if !has(out, "the window is still open") {
				t.Errorf("the script closed the window, so nobody can read why it stopped")
			}
		})
	}
	for name, w := range notRun {
		t.Run("goes on: "+name, func(t *testing.T) {
			t.Parallel()
			code, out, dir := w.installOnWindows(t)
			got, files := windowsRunos(dir)
			if code != 0 || got != newRunos || files != complete || !has(out, "Signature verification skipped") || has(out, "RemoteException") {
				t.Errorf("exit %d, runos.exe %q, files %q, want an install with a warning\n%.900s", code, got, files, out)
			}
		})
	}
	code, out, dir := world{ghExit: "0", ghOutput: verified}.installOnWindows(t)
	if got, _ := windowsRunos(dir); code != 0 || got != newRunos || !has(out, "Verified build-provenance attestation signature") {
		t.Errorf("a valid signature: exit %d, runos.exe %q\n%s", code, got, out)
	}
	if !has(out, "GH_HOST is ghe.example.com, errors: Continue") {
		t.Errorf("the installer runs in the user's session and must leave its settings as they were\n%s", out)
	}
}

// TestAFullDiskKeepsTheOldBinaryOnWindows: as TestAFullDiskKeepsTheOldBinary.
func TestAFullDiskKeepsTheOldBinaryOnWindows(t *testing.T) {
	t.Parallel()
	for old, want := range map[string]string{"": "", "the old runos": "runos.exe"} {
		code, out, dir := world{noGh: true, diskFull: true, oldRunos: old}.installOnWindows(t)
		if got, files := windowsRunos(dir); code != 1 || got != old || files != want || !has(out, "Installation aborted") {
			t.Errorf("old %q: exit %d, runos.exe %q, files %q, want exit 1 and all as before\n%s", old, code, got, files, out)
		}
	}
	code, out, dir := world{noGh: true, oldRunos: "the old runos"}.installOnWindows(t)
	if got, files := windowsRunos(dir); code != 0 || got != newRunos || files != complete {
		t.Errorf("a new binary over an old one: exit %d, runos.exe %q, files %q\n%s", code, got, files, out)
	}
}

// TestAMoveThatFailsNeverLeavesTheUserWithoutRunos: the old runos.exe goes back. When even that fails,
// both files are still there and the text says where.
func TestAMoveThatFailsNeverLeavesTheUserWithoutRunosOnWindows(t *testing.T) {
	const old = "the old runos"
	for _, fails := range []string{"away", "new", "all"} {
		t.Run(fails, func(t *testing.T) {
			t.Parallel()
			code, out, dir := world{noGh: true, oldRunos: old, moveFails: fails}.installOnWindows(t)
			got, files := windowsRunos(dir)
			if code != 1 || !has(out, "Installation aborted") || !has(out, "The process cannot access the file") {
				t.Errorf("exit %d, want exit 1 and the cause\n%s", code, out)
			}
			if fails != "all" {
				if got != old || files != complete {
					t.Errorf("runos.exe %q, files %q, want the old one back and no other file\n%s", got, files, out)
				}
				return
			}
			kept := map[string]string{}
			for _, name := range strings.Fields(files) {
				body, _ := os.ReadFile(filepath.Join(dir, "RunOS", "bin", name))
				if has(out, name) {
					kept[string(body)] = name
				}
			}
			if kept[old] == "" || kept[newRunos] == "" {
				t.Errorf("files %q, want the old and the new one, both named in the text\n%s", files, out)
			}
		})
	}
}

// TestAReleaseWithoutTheDriverSaysSo: the first releases had no VPN on Windows, and a new archive could
// lose the file.
func TestAReleaseWithoutTheDriverSaysSoOnWindows(t *testing.T) {
	t.Parallel()
	const missing = "has no wintun.dll"
	code, out, dir := world{noGh: true, noDriver: true}.installOnWindows(t)
	if got, files := windowsRunos(dir); code != 0 || got != newRunos || files != "runos.exe" || !has(out, missing) {
		t.Errorf("exit %d, runos.exe %q, files %q, want an install that says what is missing\n%s", code, got, files, out)
	}
	if _, out, _ = (world{noGh: true}).installOnWindows(t); has(out, missing) {
		t.Errorf("the driver is there\n%s", out)
	}
}

// TestAnInstallRemovesWhatAStoppedOneLeft: a window that closes at the wrong moment leaves files, and a
// runos that ran could not be removed.
func TestAnInstallRemovesWhatAStoppedOneLeftOnWindows(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	folder := filepath.Join(dir, "RunOS", "bin")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	id := strings.Repeat("0a", 16)
	for _, name := range []string{".runos.exe." + id + ".old", ".runos.exe." + id + ".new", ".wintun.dll." + id + ".new", "notes.old"} {
		if err := os.WriteFile(filepath.Join(folder, name), []byte("left"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	code, out, _ := world{noGh: true}.installOnWindowsIn(t, dir)
	if got, files := windowsRunos(dir); code != 0 || got != newRunos || files != "notes.old "+complete {
		t.Errorf("exit %d, files %q, want the install and only the file of the user besides\n%s", code, files, out)
	}
}

// TestAFailedDownloadSaysWhyOnWindows: as TestAFailedDownloadSaysWhy.
func TestAFailedDownloadSaysWhyOnWindows(t *testing.T) {
	t.Parallel()
	for _, w := range noNetwork(".zip") {
		code, out, dir := w.installOnWindows(t)
		if got, _ := windowsRunos(dir); code != 1 || got != "" || !has(out, "The remote name could not be resolved") || has(out, "is pending") {
			t.Errorf("%+v: exit %d, want exit 1, nothing installed and the cause\n%s", w, code, out)
		}
	}
	w := world{noGh: true, noDownload: ".sha256", notFound: true, release: "v1.22.3"}
	if code, out, _ := w.installOnWindows(t); code != 1 || !has(out, "version v1.22.3 is pending verification") {
		t.Errorf("exit %d, want exit 1 and that the release waits\n%s", code, out)
	}
}

// TestTheWindowsInstallerTakesTheDigestFromTheRegistryItself: Windows PowerShell follows a redirect from
// https to http, so the pointer and the digest allow none. GitHub redirects the archive, and the digest
// guards that one.
func TestTheWindowsInstallerTakesTheDigestFromTheRegistryItself(t *testing.T) {
	t.Parallel()
	_, out, dir := world{noGh: true}.installOnWindows(t)
	raw, _ := os.ReadFile(filepath.Join(dir, "downloads.log"))
	calls := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(calls) != 3 {
		t.Fatalf("%d downloads, want the pointer, the digest and the archive: %q\n%s", len(calls), calls, out)
	}
	for _, call := range calls[:2] {
		if !strings.Contains(call, "redirects=0 ") {
			t.Errorf("%s: can follow a redirect", call)
		}
	}
	for i, want := range []string{"seconds=30", "seconds=30,", "seconds=60,60"} {
		if !strings.HasSuffix(strings.TrimSpace(calls[i]), want) {
			t.Errorf("%s: want %s, so that no download waits for ever", calls[i], want)
		}
	}
}

// TestWindowsPowerShellAndARealServer: the stand-ins above only see that the script asks for no
// redirect and has limits, and give an error of their own for a missing page. This is what PowerShell does
// with a real server.
func TestWindowsPowerShellAndARealServer(t *testing.T) {
	t.Parallel()
	mux := http.NewServeMux()
	mux.HandleFunc("/digest", func(w http.ResponseWriter, _ *http.Request) { _, _ = fmt.Fprint(w, "the digest") })
	mux.Handle("/moved", http.RedirectHandler("/digest", http.StatusFound))
	end := make(chan struct{})
	mux.HandleFunc("/silent", func(http.ResponseWriter, *http.Request) { <-end })
	mux.HandleFunc("/stops", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "1000000")
		_, _ = w.Write(make([]byte, 1000))
		w.(http.Flusher).Flush()
		<-end
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	defer close(end)
	cmd := exec.Command(powershell(t), "-NoProfile", "-NonInteractive", "-Command", `
$ErrorActionPreference = "Stop"
$ProgressPreference = "SilentlyContinue"
$got = @()
foreach ($page in "digest", "moved") {
    try { $got += "$page " + (Invoke-WebRequest -Uri "$env:SERVER/$page" -UseBasicParsing -TimeoutSec 30 -MaximumRedirection 0).Content } catch { $got += "$page refused" }
    try { $got += "$page " + (Invoke-RestMethod -Uri "$env:SERVER/$page" -TimeoutSec 30 -MaximumRedirection 0) } catch { $got += "$page refused" }
}
try { [void](Invoke-WebRequest -Uri "$env:SERVER/missing" -UseBasicParsing -TimeoutSec 30 -MaximumRedirection 0) } catch { $got += "missing " + [int]$_.Exception.Response.StatusCode }
try { Invoke-WebRequest -Uri "$env:SERVER/silent" -OutFile "$env:HOME/out" -UseBasicParsing -TimeoutSec 2 } catch { $got += "silent ends" }
# Windows PowerShell 5.1 does not have this limit. It ends after 5 minutes by itself, too long for a test.
if ((Get-Command Invoke-WebRequest).Parameters.ContainsKey("OperationTimeoutSeconds")) {
    try { Invoke-WebRequest -Uri "$env:SERVER/stops" -OutFile "$env:HOME/out" -UseBasicParsing -TimeoutSec 60 -OperationTimeoutSeconds 2 } catch { $got += "stops ends" }
} else { $got += "stops ends" }
Write-Output ($got -join ", ")`)
	cmd.Env = powershellEnv("", "SERVER="+server.URL, "HOME="+t.TempDir())
	out, err := cmd.CombinedOutput()
	if want := "digest the digest, digest the digest, moved refused, moved refused, missing 404, silent ends, stops ends"; err != nil || !has(string(out), want) {
		t.Errorf("%v, want %q\n%s", err, want, out)
	}
}

// TestAWindowsScriptThatIsCutOffIsAnError: as TestAScriptThatIsCutOffIsAnError. PowerShell reads a whole
// script before it runs a line, so it is enough that no part of the script can be read as a script.
func TestAWindowsScriptThatIsCutOffIsAnError(t *testing.T) {
	t.Parallel()
	cmd := exec.Command(powershell(t), "-NoProfile", "-NonInteractive", "-Command", `
$ErrorActionPreference = "Stop"
$script = (Get-Content -Raw cli-install.ps1).TrimEnd()
[void][scriptblock]::Create($script)
for ($cut = 3; $cut -lt $script.Length; $cut += 97) {
    try { [void][scriptblock]::Create($script.Substring(0, $cut)) } catch { continue }
    Write-Output "cut after $cut of $($script.Length) characters: a complete script"; exit 1
}
Write-Output "every cut is refused"`)
	cmd.Env = powershellEnv("", "HOME="+t.TempDir())
	if out, err := cmd.CombinedOutput(); err != nil || !has(string(out), "every cut is refused") {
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
