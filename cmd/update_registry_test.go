package cmd

import (
	"fmt"
	"net/http"
	"runtime"
	"strings"
	"testing"
)

// FCR 3910: `runos update` compared an archive only with the checksums.txt of the same GitHub
// release. Whoever replaces the files of a release replaces both. The installer asks the RunOS
// digest registry, and an update must too. The checksums.txt of the harness always matches here.
func TestAnUpdateInstallsOnlyWhatTheDigestRegistryKnows(t *testing.T) {
	status := func(code int) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "no", code) }
	}
	for _, tc := range []struct {
		name     string
		registry http.HandlerFunc
		want     string
	}{
		{"the archive was replaced", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprintln(w, strings.Repeat("ab", 32)) }, "does not match the digest"},
		{"the version is not in the registry", status(http.StatusNotFound), "has no digest"},
		{"the registry fails", status(http.StatusServiceUnavailable), "status 503"},
		{"the registry does not answer", func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }, "did not answer"},
		{"the answer is a web page", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "<html>sign in to this wifi</html>") }, "is not a digest"},
		{"the answer is empty", func(http.ResponseWriter, *http.Request) {}, "is not a digest"},
	} {
		for _, flags := range [][]string{nil, {"--force"}} {
			t.Run(fmt.Sprint(tc.name, flags), func(t *testing.T) {
				h := newForceHarness(t, "1.24.1", "1.24.2", false)
				h.registry = tc.registry
				result, err := h.run(t, flags...)
				if err == nil || !strings.Contains(err.Error(), tc.want) {
					t.Errorf("err = %v, want one that contains %q", err, tc.want)
				}
				if h.binary(t) != oldBinary || result.CLI.Updated {
					t.Errorf("the archive was installed: updated %v", result.CLI.Updated)
				}
			})
		}
	}
}

// The registry is asked for the digest of this version and this platform, as the installer asks.
func TestAnUpdateAsksTheRegistryForItsOwnArchive(t *testing.T) {
	h := newForceHarness(t, "1.24.1", "1.24.2-rc.1", false)
	if _, err := h.run(t); err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf("/validated/v1.24.2-rc.1/runos-%s-%s.sha256", runtime.GOOS, runtime.GOARCH)
	if len(h.asked) != 1 || h.asked[0] != want {
		t.Errorf("asked the registry for %v, want %s", h.asked, want)
	}
	if h.binary(t) != newBinary {
		t.Errorf("binary %q, want the release", h.binary(t))
	}
}
