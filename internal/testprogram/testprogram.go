/*
Package testprogram builds the runos program that a test starts. Test support only.

The guards of internal/testguard work inside a test binary. A runos that a test builds and starts is
another process, so it needs them too: without them a test that forgets a temp HOME reads the sign-in
of the person who runs the tests, and one that forgets --socket talks to the VPN service of the
machine. So this package builds the program with the guards on. The linker sets them. No environment
variable and no flag can, and a release build never does.

They do not cover the commands that install or remove the VPN service: those need root. Start none of
them in a test.
*/
package testprogram

import (
	"os"
	"os/exec"
	"strings"
)

const module = "github.com/runos-official/cli"

// cacheSettings are the settings of Go that lie under HOME when nothing names them.
var cacheSettings = []string{"GOENV", "GOPATH", "GOCACHE", "GOMODCACHE"}

/*
machineCaches is read when the test binary starts, before a test sets a HOME of its own. Under another
HOME Go would download every module into the temp folder of that test, as read-only folders that the
cleanup of the test cannot remove. scripts/go_test.sh does the same, but the public CI runs `go test`.
*/
var machineCaches = readMachineCaches()

func readMachineCaches() []string {
	out, err := exec.Command("go", append([]string{"env"}, cacheSettings...)...).Output()
	values := strings.Split(strings.TrimRight(string(out), "\r\n"), "\n")
	if err != nil || len(values) != len(cacheSettings) {
		return nil // the build says what is wrong with Go
	}
	env := make([]string, len(values))
	for i, value := range values {
		env[i] = cacheSettings[i] + "=" + strings.TrimSpace(value)
	}
	return env
}

// BuildCommand returns the command that builds runos into the file out. Run it inside this module.
func BuildCommand(out string) *exec.Cmd { return buildCommand(out, os.TempDir()) }

// buildCommand builds a program that uses only files under tempRoot.
func buildCommand(out, tempRoot string) *exec.Cmd {
	command := exec.Command("go", "build", "-ldflags", "-X '"+module+"/internal/testguard.tempRoot="+tempRoot+"'", "-o", out, module)
	command.Env = append(os.Environ(), machineCaches...)
	return command
}
