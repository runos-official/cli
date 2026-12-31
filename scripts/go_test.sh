#!/usr/bin/env bash
#
# go test, out of reach of the sign-in of the person who runs it.
#
# Usage: scripts/go_test.sh ./...        # the arguments go to `go test`
#
# The release gate and `make test` run the suite on the machine of a person who uses this CLI. The code
# refuses the real config, credential store and VPN service in a test (internal/testguard). This script
# is the second line: the tests get an empty home folder, and neither the RUNOS_ variables nor the KUBECONFIG of the shell.
#
# The home lies BESIDE the temp folder and not inside it. A test that forgets its own HOME is still
# refused, and does not pass in silence. /tmp keeps the paths of the test sockets short enough for macOS.
#
# Some tests compare the mode of a new file, so the tests get the usual umask and not that of the shell.
#
set -euo pipefail
umask 022

# The caches and settings of Go lie under HOME by default. Keep them where they are.
for name in GOENV GOPATH GOCACHE GOMODCACHE; do
  value="$(go env "$name")"
  if [[ -n "$value" ]]; then export "$name=$value"; fi
done

root="$(mktemp -d /tmp/runos-test.XXXXXX)"
trap 'rm -rf -- "$root"' EXIT
mkdir "$root/home" "$root/tmp"

for name in "${!RUNOS_@}" KUBECONFIG XDG_CONFIG_HOME; do unset "$name"; done
export HOME="$root/home" TMPDIR="$root/tmp"
# In a new home every go command starts a telemetry process that goes on after the command. It would write
# there while the trap removes the folder. This is the one go command that starts none, and no variable
# of the environment does the same.
go telemetry off
go test "$@"
