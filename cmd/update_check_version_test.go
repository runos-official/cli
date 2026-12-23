package cmd

import (
	"strings"
	"testing"
)

// FCR 241: a check said that an update is available and not which one.
func TestUpdateCheckNamesTheLatestVersion(t *testing.T) {
	h := newForceHarness(t, "1.24.1", "1.24.2", false)
	result, err := h.run(t, "--check")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.progress.String(), "Latest CLI version: 1.24.2\n") {
		t.Errorf("output %q does not name the latest version", h.progress.String())
	}
	// The JSON document is as it was.
	if !result.CLI.UpdateAvailable || result.CLI.Version != "1.24.2" || result.CLI.Message != "A CLI update is available." {
		t.Errorf("result %+v", result.CLI)
	}
	if h.downloads != 0 {
		t.Errorf("a check downloaded %d files", h.downloads)
	}
}
