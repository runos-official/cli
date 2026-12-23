package installer

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// These need Windows itself. The CI job on Windows runs them, see powershell.

// oldThatRuns puts a real program in place as runos.exe and starts it.
func oldThatRuns(t *testing.T, dir string) (old string) {
	t.Helper()
	path := filepath.Join(dir, "RunOS", "bin", "runos.exe")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	playAs(t, path)
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	running := exec.Command(path)
	if err := running.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = running.Process.Kill()
		_ = running.Wait()
	})
	return string(body)
}

// TestWindowsReplacesARunosThatRuns: the VPN service or the MCP server of an editor can keep runos.exe
// running. The old program goes on under another name, and the next install removes it.
func TestWindowsReplacesARunosThatRuns(t *testing.T) {
	_ = powershell(t)
	dir := t.TempDir()
	oldThatRuns(t, dir)
	code, out, _ := world{noGh: true}.installOnWindowsIn(t, dir)
	if got, files := windowsRunos(dir); code != 0 || got != newRunos {
		t.Errorf("exit %d, %d bytes, files %q, want the new runos\n%s", code, len(got), files, out)
	}
}

// TestWindowsKeepsARunosWhenTheNewFileIsHeld: another program opens the new file as soon as it is there,
// as a virus scanner does. Whether it is early enough differs, so both ends are right: the old runos
// with an error, or the new one.
func TestWindowsKeepsARunosWhenTheNewFileIsHeld(t *testing.T) {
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

// TestTheWindowsPathHasTheFolderOnce: also after a second install.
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
