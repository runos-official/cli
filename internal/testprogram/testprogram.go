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
)

const module = "github.com/runos-official/cli"

/*
startEnv is the environment in which the test binary started, before a test set a HOME of its own. A build
runs in it. Under the HOME of a test Go would download every module there, as read-only folders that the
cleanup cannot remove, and its telemetry process would still write there after the build.

Do not ask Go for its settings here: a test binary that starts itself again with another HOME would then
run Go under that HOME.
*/
var startEnv = os.Environ()

// BuildCommand returns the command that builds runos into the file out. Run it inside this module.
func BuildCommand(out string) *exec.Cmd { return buildCommand(out, os.TempDir()) }

// buildCommand builds a program that uses only files under tempRoot.
func buildCommand(out, tempRoot string) *exec.Cmd {
	command := exec.Command("go", "build", "-ldflags", "-X '"+module+"/internal/testguard.tempRoot="+tempRoot+"'", "-o", out, module)
	command.Env = append([]string(nil), startEnv...)
	return command
}
