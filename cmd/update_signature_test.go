package cmd

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// FCR 3919: the installers ask gh for the signature of a release, and `runos update` did not. The digests
// of the harness always match here.
func TestAnUpdateStopsWhenGhDoesNotConfirmTheSignature(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in for gh is a shell script")
	}
	for _, row := range []struct{ name, answer, want, says string }{
		{"confirmed", `echo '[{"verificationResult":{}}]'`, newBinary, "Verified the build signature"},
		{"not signed", `echo 'Error: no attestations found' >&2; exit 1`, oldBinary, "no attestations found"},
		{"gh has no sign-in", `echo 'run: gh auth login' >&2; exit 4`, newBinary, "signature of the release was not checked"},
		{"no gh", "", newBinary, "is not installed"},
	} {
		for _, flags := range [][]string{nil, {"--force"}} {
			t.Run(strings.Join(append([]string{row.name}, flags...), " "), func(t *testing.T) {
				h := newForceHarness(t, "1.24.1", "1.24.2", false)
				if row.answer != "" {
					script := "#!/bin/sh\ncase \"$*\" in *--help*) exit 0;; esac\n" + row.answer + "\n"
					if err := os.WriteFile(filepath.Join(os.Getenv("PATH"), "gh"), []byte(script), 0o755); err != nil {
						t.Fatal(err)
					}
				}
				result, err := h.run(t, flags...)
				if got := h.binary(t); got != row.want || (err == nil) != (row.want == newBinary) || result.CLI.Updated != (row.want == newBinary) {
					t.Errorf("binary %q, updated %v, err %v; want %q", got, result.CLI.Updated, err, row.want)
				}
				if !strings.Contains(h.progress.String(), row.says) {
					t.Errorf("the progress does not say %q:\n%s", row.says, h.progress)
				}
			})
		}
	}
}
