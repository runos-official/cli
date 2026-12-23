package installer

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// installWithAttestation runs a whole install in a fake world where the digest check passes and
// `gh attestation verify` ends with ghExit after it printed ghOutput. It returns the exit code,
// what the script printed, and whether a runos binary was installed.
func installWithAttestation(t *testing.T, ghExit, ghOutput string) (int, string, bool) {
	t.Helper()
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash is not installed")
	}
	dir := t.TempDir()
	stubs, dest := filepath.Join(dir, "bin"), filepath.Join(dir, "dest")
	for _, d := range []string{stubs, dest} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, real := range []string{"sed", "head", "tr", "grep", "awk", "cat", "rm", "mkdir", "mktemp", "chmod"} {
		path, lookErr := exec.LookPath(real)
		if lookErr != nil {
			t.Skipf("%s is not installed", real)
		}
		if err := os.Symlink(path, filepath.Join(stubs, real)); err != nil {
			t.Fatal(err)
		}
	}
	for name, body := range map[string]string{
		"uname":     `case "$1" in -s) echo Linux;; *) echo x86_64;; esac`,
		"sha256sum": `printf '%064d  %s\n' 0 "$1"`,
		"tar":       `while [ "$1" != -C ]; do shift; done; echo binary > "$2/runos"`,
		"gh":        `case " $* " in *" --help "*) exit 0;; esac; cat "$WORK/gh.out" >&2; exit "$GH_EXIT"`,
		"curl": `out=""; url=""
while [ $# -gt 0 ]; do case "$1" in -o) out="$2"; shift;; -*) ;; *) url="$1";; esac; shift; done
case "$url" in
  *.sha256) printf '%064d\n' 0;;
  *.tar.gz) echo archive > "$out";;
  *) exit 22;;
esac`,
	} {
		if err := os.WriteFile(filepath.Join(stubs, name), []byte("#!"+bash+"\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "gh.out"), []byte(ghOutput), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bash, "cli-install.sh", "--release", "v1.22.3", "--install-dir", dest)
	cmd.Env = []string{"PATH=" + stubs, "WORK=" + dir, "HOME=" + dir, "TMPDIR=" + dir, "GH_EXIT=" + ghExit}
	out, err := cmd.CombinedOutput()
	code := 0
	if exitErr, ok := err.(*exec.ExitError); ok {
		code = exitErr.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	_, statErr := os.Stat(filepath.Join(dest, "runos"))
	return code, string(out), statErr == nil
}

// TestAFailedSignatureStopsTheInstall: a verdict "not valid" must never become a warning, however
// much gh prints after it. The long output is more than a pipe holds. When the script piped it into
// `grep -q`, grep stopped at the verdict, the writer broke, and with pipefail the check said "no
// verdict": the script warned and installed the archive.
func TestAFailedSignatureStopsTheInstall(t *testing.T) {
	long := strings.Repeat("a line of detail that gh prints after its verdict\n", 8000)
	for name, output := range map[string]string{
		"short":                  "Error: verification failed\n",
		"with a long output":     "Error: verification failed\n" + long,
		"after a long output":    long + "Error: verification failed\n",
		"another issuer":         "Error: expected Issuer to be A, got B\n" + long,
		"another workflow":       "the certificate identity DOES NOT MATCH\n" + long,
		"an invalid signature":   "Signature of the bundle is invalid\n" + long,
		"verifying, then errors": "Error: verifying with issuer \"sigstore.dev\"\n" + long,
	} {
		t.Run(name, func(t *testing.T) {
			code, out, installed := installWithAttestation(t, "1", output)
			if code != 1 || installed || !strings.Contains(out, "signature verification failed") {
				t.Errorf("exit %d, installed %v, want exit 1 and nothing installed\n%.400s", code, installed, out)
			}
		})
	}
}

// TestWithoutAVerdictTheInstallGoesOn: gh that could not check (no sign-in, offline) warns only,
// because the digest check pinned this archive already. The words of a verdict must be on one line.
func TestWithoutAVerdictTheInstallGoesOn(t *testing.T) {
	for name, c := range map[string]struct{ exit, output, want string }{
		"not signed in":     {"4", "To get started with GitHub CLI, please run:  gh auth login\n", "Signature verification skipped"},
		"on two lines":      {"1", "looking for a signature\nthe request failed: no route to host\n", "Signature verification skipped"},
		"a valid signature": {"0", "Verification succeeded!\n", "Verified build-provenance attestation signature"},
	} {
		t.Run(name, func(t *testing.T) {
			code, out, installed := installWithAttestation(t, c.exit, c.output)
			if code != 0 || !installed || !strings.Contains(out, c.want) {
				t.Errorf("exit %d, installed %v, want an install that says %q\n%s", code, installed, c.want, out)
			}
		})
	}
}
