package installer

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// world is a fake world for a whole install, where the digest check passes.
type world struct {
	ghExit, ghOutput string // what `gh attestation verify` answers
	noGh, oldGh      bool   // gh is absent, or has no `attestation verify`
	brokenGh         string // what a gh that fails at every call prints
	diskFull         bool   // the unpacked file does not fit
	oldRunos         string // the content of a runos that is there before
	noDownload       string // the end of an address that does not answer
	notFound         bool   // that address answers 404
	release          string // the release that the user asks for
	moveFails        string // Windows only: which move of runos.exe fails, see asOnWindows
	realRunos        bool   // Windows only: runos.exe in the archive is a program that runs
	noDriver         bool   // Windows only: the archive has no wintun.dll, as the first releases
}

// ghStandIn answers as the world says. It refuses to work when it is not told to ask github.com. Like the
// real gh in a pipe, it prints a result only when it is asked for JSON.
const ghStandIn = `[ -z "$OLD_GH" ] || { echo 'unknown command "attestation" for "gh"' >&2; exit 1; }
[ -z "$BROKEN_GH" ] || { echo "$BROKEN_GH" >&2; exit 1; }
case " $* " in *" --help "*) exit 0;; esac
[ "$GH_HOST" = github.com ] || { echo "An unsupported host was detected." >&2; exit 1; }
[ "$GH_EXIT" != 0 ] || { case " $* " in *" --format json "*) cat "$WORK/gh.out";; esac; exit 0; }
cat "$WORK/gh.out" >&2; exit "$GH_EXIT"`

// install runs the script and returns its exit code, its output and the folder of the world: dest is the
// install folder, curl.log has the arguments of each download.
func (w world) install(t *testing.T) (int, string, string) {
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
	for _, real := range []string{"sed", "head", "tr", "grep", "awk", "cat", "rm", "mkdir", "mktemp", "chmod", "mv"} {
		path, lookErr := exec.LookPath(real)
		if lookErr != nil {
			t.Skipf("%s is not installed", real)
		}
		if err := os.Symlink(path, filepath.Join(stubs, real)); err != nil {
			t.Fatal(err)
		}
	}
	tools := map[string]string{
		"uname":     `case "$1" in -s) echo Linux;; *) echo x86_64;; esac`,
		"sha256sum": `printf '%064d  %s\n' 0 "$1"`,
		"tar": `to=""; for a in "$@"; do case "$a" in -*O*) to=stdout;; esac; done
if [ -z "$to" ]; then while [ "$1" != -C ]; do shift; done; exec > "$2/runos"; fi
[ -z "$DISK_FULL" ] || { echo half; echo "No space left on device" >&2; exit 2; }
echo binary`,
		"gh": ghStandIn,
		"curl": `echo "$*" >> "$WORK/curl.log"; out=""; url=""
while [ $# -gt 0 ]; do case "$1" in -o) out="$2"; shift;; -*) ;; *) url="$1";; esac; shift; done
case "$url" in *"${NO_DOWNLOAD:-nothing}") if [ -n "$NOT_FOUND" ]; then echo "curl: (56) The requested URL returned error: 404" >&2; exit 56; fi
  echo "curl: (6) Could not resolve host" >&2; exit 6;; esac
case "$url" in
  */current.json) echo '{"version":"v1.22.3"}';;
  *.sha256) printf '%064d\n' 0;;
  *.tar.gz) echo archive > "$out";;
  *) exit 22;;
esac`,
	}
	if w.noGh {
		delete(tools, "gh")
	}
	for name, body := range tools {
		if err := os.WriteFile(filepath.Join(stubs, name), []byte("#!"+bash+"\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "gh.out"), []byte(w.ghOutput), 0o600); err != nil {
		t.Fatal(err)
	}
	if w.oldRunos != "" {
		if err := os.WriteFile(filepath.Join(dest, "runos"), []byte(w.oldRunos), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command(bash, "cli-install.sh", "--install-dir", dest)
	cmd.Env = []string{"PATH=" + stubs, "WORK=" + dir, "HOME=" + dir, "TMPDIR=" + dir, "GH_EXIT=" + w.ghExit, "GH_HOST=ghe.example.com", "BROKEN_GH=" + w.brokenGh}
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
	out, err := cmd.CombinedOutput()
	code := 0
	if exitErr, ok := err.(*exec.ExitError); ok {
		code = exitErr.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return code, string(out), dir
}

const apiURL = "https://api.github.com/repos/runos-official/cli/attestations/sha256:00?per_page=30"

const signIn = "To get started with GitHub CLI, please run:  gh auth login\n"

// longText is more than a pipe holds: a check that pipes the text into a reader that stops early must not pass.
var longText = strings.Repeat("a line of detail that gh prints after its verdict\n", 8000)

// The answers of gh, for both installers. The texts are those of gh 2.89 and 2.49, most of them seen
// with a real release.

// refusals are the answers that stop an install, by what they mean.
var refusals = map[string]string{
	"not signed at all":              "\nError: no attestations found\n",
	"not signed, as the API says it": "\nError: HTTP 404: Not Found (" + apiURL + ")\n",
	"another repository":             "\nError: expected SourceRepositoryURI to be https://github.com/runos-official/cli, got https://github.com/example/cli\n",
	"another owner":                  "\nError: expected SourceRepositoryOwnerURI to be https://github.com/runos-official, got https://github.com/example\n",
	"another workflow":               "\nError: verifying with issuer \"sigstore.dev\"\n",
	"an unknown issuer":              "\nError: failed to choose verifier based on provided bundle issuer: leaf certificate issuer is not recognized\n",
	"nothing verified":               "\nError: no attestations were verified\n",
	"a broken bundle":                "\nError: failed to get bundle issuer: leaf cert not found\n",
	"no right to ask":                "\nError: HTTP 403: Resource not accessible by integration (" + apiURL + ")\n",
	"a network that reads TLS":       "\nError: Get \"" + apiURL + "\": tls: failed to verify certificate: x509: certificate signed by unknown authority\n",
	"a text nobody knows":            "\nError: the flux capacitor is empty\n",
	"no text":                        "",
	"a long text after the verdict":  "Error: verification failed\n" + longText,
	"a long text before the verdict": longText + "Error: verification failed\n",
}

// notRun are the worlds where the check could not run, so the install goes on with a warning.
var notRun = map[string]world{
	"no gh":                                   {noGh: true},
	"an old gh":                               {oldGh: true},
	"not signed in":                           {ghExit: "4", ghOutput: signIn},
	"an expired sign-in":                      {ghExit: "1", ghOutput: "\nError: HTTP 401: Bad credentials (" + apiURL + ")\n"},
	"a rate limit":                            {ghExit: "1", ghOutput: "\nError: HTTP 403: API rate limit exceeded for user ID 1. (" + apiURL + ")\n"},
	"too many requests":                       {ghExit: "1", ghOutput: "\nError: HTTP 429: Too Many Requests (" + apiURL + ")\n"},
	"GitHub is down":                          {ghExit: "1", ghOutput: "\nError: HTTP 503: Service Unavailable (" + apiURL + ")\n"},
	"storage is down":                         {ghExit: "1", ghOutput: "\nError: failed to fetch bundle with URL: attestation bundle with URL https://x returned status code 502\n"},
	"Sigstore is down":                        {ghExit: "1", ghOutput: "\nError: failed to create TUF client: tuf refresh failed: failed to download https://tuf-repo-cdn.sigstore.dev/12.root.json, http status code: 503\n"},
	"a proxy that wants a password":           {ghExit: "1", ghOutput: "\nError: Get \"" + apiURL + "\": Proxy Authentication Required\n"},
	"a connection that breaks on Windows":     {ghExit: "1", ghOutput: "\nError: Get \"" + apiURL + "\": read tcp 192.0.2.5:50123->192.0.2.1:443: wsarecv: An existing connection was forcibly closed by the remote host.\n"},
	"a connection that breaks while gh sends": {ghExit: "1", ghOutput: "\nError: Post \"https://x\": write tcp 192.0.2.5:50123->192.0.2.1:443: wsasend: An existing connection was forcibly closed by the remote host.\n"},
	"no DNS":                                  {ghExit: "1", ghOutput: "error connecting to api.github.com\ncheck your internet connection or https://githubstatus.com\n"},
	"no route":                                {ghExit: "1", ghOutput: "\nError: Get \"" + apiURL + "\": dial tcp 192.0.2.1:443: connect: network is unreachable\n"},
	"a dead proxy":                            {ghExit: "1", ghOutput: "\nError: Get \"" + apiURL + "\": proxyconnect tcp: dial tcp 127.0.0.1:1: connect: connection refused\n"},
	"no trust roots":                          {ghExit: "1", ghOutput: "error creating Sigstore verifier: no valid Sigstore verifiers could be initialized\n"},
	"no public root":                          {ghExit: "1", ghOutput: "\nError: failed to choose verifier based on provided bundle issuer: public good verifier is not available (initialization may have failed)\n"},
}

// verified is the yes of gh, cut to the part that says it: the JSON of a real release has it once a row.
const verified = `[{"attestation":{"bundle":{}},"verificationResult":{"signature":{},"statement":{}}}]` + "\n"

// noYes are the worlds that must stop the install.
func noYes() map[string]world {
	worlds := map[string]world{
		"a gh that fails at every call": {brokenGh: "failed to read configuration"},
		// CVE-2025-25204: gh 2.61.0 to 2.66.1 did not check, and ends with 0.
		"exit 0 with no output":                    {ghExit: "0"},
		"exit 0 with an empty list":                {ghExit: "0", ghOutput: "[]\n"},
		"exit 0 with a text that means no network": {ghExit: "0", ghOutput: "dial tcp: i/o timeout\n"},
	}
	for name, output := range refusals {
		worlds[name] = world{ghExit: "1", ghOutput: output}
	}
	return worlds
}

const whatToDo = "update the GitHub CLI (gh) and run this installer again"

// TestOnlyACheckThatCouldNotRunLetsTheInstallGoOn: gh present and signed in must say yes. The script
// goes on without a yes only when the check could not run. Every other answer stops, also one that the
// script does not know, because the next gh can use other words for "not signed".
func TestOnlyACheckThatCouldNotRunLetsTheInstallGoOn(t *testing.T) {
	for name, w := range noYes() {
		t.Run("stops: "+name, func(t *testing.T) {
			code, out, dir := w.install(t)
			_, err := os.Stat(filepath.Join(dir, "dest", "runos"))
			if code != 1 || err == nil || !strings.Contains(out, "Installation aborted") || !strings.Contains(out, whatToDo) {
				t.Errorf("exit %d, installed %v, want exit 1, nothing installed and what to do\n%.600s", code, err == nil, out)
			}
		})
	}
	for name, w := range notRun {
		t.Run("goes on: "+name, func(t *testing.T) {
			code, out, dir := w.install(t)
			got, _ := os.ReadFile(filepath.Join(dir, "dest", "runos"))
			if code != 0 || string(got) != "binary\n" || !strings.Contains(out, "Signature verification skipped") {
				t.Errorf("exit %d, runos %q, want an install with a warning\n%s", code, got, out)
			}
		})
	}
	code, out, dir := world{ghExit: "0", ghOutput: verified}.install(t)
	_, err := os.Stat(filepath.Join(dir, "dest", "runos"))
	if code != 0 || err != nil || !strings.Contains(out, "Verified build-provenance attestation signature") {
		t.Errorf("a valid signature: exit %d, installed %v\n%s", code, err == nil, out)
	}
}

// TestAFullDiskKeepsTheOldBinary: the new file is written beside the old one and takes its name only
// when it is complete.
func TestAFullDiskKeepsTheOldBinary(t *testing.T) {
	for _, old := range []string{"", "the old runos"} {
		code, out, dir := world{noGh: true, diskFull: true, oldRunos: old}.install(t)
		got, _ := os.ReadFile(filepath.Join(dir, "dest", "runos"))
		left, _ := os.ReadDir(filepath.Join(dir, "dest"))
		if code != 1 || string(got) != old || (old == "") != (len(left) == 0) || !strings.Contains(out, "Installation aborted") {
			t.Errorf("old %q: exit %d, runos %q, %d files left, want exit 1 and all as before\n%s", old, code, got, len(left), out)
		}
	}
	code, _, dir := world{noGh: true, oldRunos: "the old runos"}.install(t)
	info, err := os.Stat(filepath.Join(dir, "dest", "runos"))
	if err != nil || code != 0 || info.Mode().Perm() != 0o755 || info.Size() != int64(len("binary\n")) {
		t.Errorf("a new binary over an old one: exit %d, %v, %v", code, info, err)
	}
}

// TestNoDownloadFollowsARedirectToHTTP: the pointer, the digest and the archive must stay on https.
func TestNoDownloadFollowsARedirectToHTTP(t *testing.T) {
	_, _, dir := world{noGh: true}.install(t)
	raw, _ := os.ReadFile(filepath.Join(dir, "curl.log"))
	calls := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(calls) != 3 {
		t.Fatalf("%d downloads, want the pointer, the digest and the archive: %q", len(calls), calls)
	}
	for _, call := range calls {
		if !strings.Contains(call, "--connect-timeout 30 --speed-limit 1 --speed-time 60 ") {
			t.Errorf("curl %s: can wait for ever", call)
		}
		if !strings.Contains(call, "--proto-redir =https ") {
			t.Errorf("curl %s: can follow a redirect to http", call)
		}
	}
}

// noNetwork has each download of an installer that can fail. With a release that the user asks for, a
// missing digest has a text of its own.
func noNetwork(archive string) []world {
	return []world{
		{noGh: true, noDownload: "current.json"},
		{noGh: true, noDownload: ".sha256"},
		{noGh: true, noDownload: ".sha256", release: "v1.22.3"},
		{noGh: true, noDownload: archive},
	}
}

// TestAFailedDownloadSaysWhy: a customer without a network must not read that a release waits for something.
func TestAFailedDownloadSaysWhy(t *testing.T) {
	for _, w := range noNetwork(".tar.gz") {
		code, out, dir := w.install(t)
		_, err := os.Stat(filepath.Join(dir, "dest", "runos"))
		if code != 1 || err == nil || !strings.Contains(out, "Could not resolve host") || strings.Contains(out, "is pending") {
			t.Errorf("%+v: exit %d, want exit 1, nothing installed and the cause\n%s", w, code, out)
		}
	}
	w := world{noGh: true, noDownload: ".sha256", notFound: true, release: "v1.22.3"}
	if code, out, _ := w.install(t); code != 1 || !strings.Contains(out, "version v1.22.3 is pending verification") {
		t.Errorf("exit %d, want exit 1 and that the release waits\n%s", code, out)
	}
}

// TestAScriptThatIsCutOffIsAnError: `curl ... | bash` runs what arrived. When the connection breaks, the
// caller must see an error, and not an exit 0 without a CLI.
func TestAScriptThatIsCutOffIsAnError(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash is not installed")
	}
	raw, err := os.ReadFile("cli-install.sh")
	if err != nil {
		t.Fatal(err)
	}
	script := strings.TrimRight(string(raw), "\n")
	first := strings.Index(script, "\n") + 3 // the first line runs nothing
	for cut := first; cut < len(script); cut += 97 {
		cmd := exec.Command(bash)
		cmd.Stdin = strings.NewReader(script[:cut])
		cmd.Env = []string{"PATH=" + t.TempDir()} // nothing to call, so nothing is downloaded
		if out, err := cmd.CombinedOutput(); err == nil {
			t.Fatalf("cut after %d of %d bytes: exit 0\n%s", cut, len(script), out)
		}
	}
}
