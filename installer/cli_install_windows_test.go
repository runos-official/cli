package installer

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

// These need Windows itself. The CI job on Windows runs them, see powershell.

// pidRuns is true while the program with this id runs. Windows gives an id again soon, so the name must fit.
func pidRuns(pid int) bool {
	process, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		return false
	}
	defer func() { _ = windows.CloseHandle(process) }()
	if ended, err := windows.WaitForSingleObject(process, 0); err != nil || ended == windows.WAIT_OBJECT_0 {
		return false
	}
	name := make([]uint16, windows.MAX_LONG_PATH)
	size := uint32(len(name))
	if err := windows.QueryFullProcessImageName(process, 0, &name[0], &size); err != nil {
		return false
	}
	base := filepath.Base(windows.UTF16ToString(name[:size]))
	return base == "gh.exe" || base == "runos.exe"
}

// oldThatRuns puts a real program in place as runos.exe and starts it. At the end nothing else may hold
// a file of the install folder.
func oldThatRuns(t *testing.T, dir string) (old string) {
	t.Helper()
	path := filepath.Join(dir, "RunOS", "bin", "runos.exe")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	body, err := testProgram()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, body, 0o755); err != nil {
		t.Fatal(err)
	}
	running := exec.Command(path)
	if err := running.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = running.Process.Kill()
		_ = running.Wait()
		if err := removeSoon(dir); err != nil {
			t.Errorf("a program still holds a file: %v", err)
		}
	})
	return string(body)
}

// TestWindowsReplacesARunosThatRuns: the VPN service or the MCP server of an editor can keep runos.exe
// running. The old program goes on under another name, and the new one runs under its own.
func TestWindowsReplacesARunosThatRuns(t *testing.T) {
	t.Parallel()
	_ = powershell(t)
	dir := t.TempDir()
	old := oldThatRuns(t, dir)
	code, out, _ := world{noGh: true, realRunos: true}.installOnWindowsIn(t, dir)
	if got, files := windowsRunos(dir); code != 0 || got != old+"new" || !has(out, "Version:     v1.22.3") {
		t.Errorf("exit %d, %d bytes, files %q, want the new runos, which says its version\n%s", code, len(got), files, out)
	}
}

// TestWindowsKeepsARunosWhenTheNewFileIsHeld: another program opens the new file as soon as it is there,
// as a virus scanner does. Whether it is early enough differs, so both ends are right: the old runos
// with an error, or the new one.
func TestWindowsKeepsARunosWhenTheNewFileIsHeld(t *testing.T) {
	t.Parallel()
	_ = powershell(t)
	dir := t.TempDir()
	old := oldThatRuns(t, dir)
	stop, stopped := make(chan struct{}), make(chan int)
	go func() {
		held := map[string]*os.File{}
		for {
			names, _ := filepath.Glob(filepath.Join(dir, "RunOS", "bin", ".runos.exe.*.new"))
			for _, name := range names {
				if held[name] == nil {
					if file, err := os.Open(name); err == nil { // Go opens without the right to rename
						held[name] = file
					}
				}
			}
			select {
			case <-stop:
				for _, file := range held {
					_ = file.Close()
				}
				stopped <- len(held)
				return
			default:
			}
		}
	}()
	code, out, _ := world{noGh: true}.installOnWindowsIn(t, dir)
	close(stop)
	t.Logf("held %d files, exit %d", <-stopped, code)
	got, files := windowsRunos(dir)
	if !(code == 1 && got == old) && !(code == 0 && got == newRunos) {
		t.Errorf("exit %d, %d bytes, files %q, want the old runos or the new one\n%s", code, len(got), files, out)
	}
}

// TestTheWindowsPathHasTheFolderOnce: also after a second install. Not parallel, because every install
// changes the Path of the same user.
func TestTheWindowsPathHasTheFolderOnce(t *testing.T) {
	dir := t.TempDir()
	for range 2 {
		if code, out, _ := (world{noGh: true}).installOnWindowsIn(t, dir); code != 0 {
			t.Fatalf("exit %d\n%s", code, out)
		}
	}
	cmd := exec.Command(powershell(t), "-NoProfile", "-NonInteractive", "-Command", `[Environment]::GetEnvironmentVariable("Path", "User")`)
	cmd.Env = powershellEnv("")
	out, err := cmd.CombinedOutput()
	flat := strings.NewReplacer("\r", "", "\n", "").Replace(string(out))
	if n := strings.Count(flat, filepath.Join(dir, "RunOS", "bin")); err != nil || n != 1 {
		t.Errorf("%v, the folder is %d times in the Path of the user, want once", err, n)
	}
}
