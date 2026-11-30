package cmd

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// TestRetiredScopedFlag_NoTerminalRunMatchesPlainRun is story 491 test 8
// (ruling on question 453, FPL659 Q1): a script that passes the retired
// flag or variable without a terminal now runs every pre-deploy check,
// with no prompt, and gets the same outcome and output as the same run
// without the flag. go test has no terminal on stdin. The drift-refused
// scenario is the one that changes for such a script: until story 491
// the flag skipped the drift check.
func TestRetiredScopedFlag_NoTerminalRunMatchesPlainRun(t *testing.T) {
	for _, sc := range goldenScenarios {
		var plain goldenRun
		for _, mode := range retiredFlagModes {
			t.Run(sc.name+"/"+mode, func(t *testing.T) {
				// No --yes: the run relies on having no terminal, as a CI
				// script does.
				flags := map[string]string{"yes": "false"}
				for k, v := range sc.flags {
					flags[k] = v
				}
				applyRetiredFlagMode(t, flags, mode)
				w := newStateWorld(t)
				run := runWorldDeploy(t, w, goldenScenario{name: sc.name, flags: flags})
				if sc.name == "drift-refused" && run.err == "<nil>" {
					t.Fatalf("the drift check did not refuse:\n%s", run)
				}
				if strings.Contains(run.stdout+run.stderr, "[y/N]") {
					t.Errorf("a run without a terminal prompted:\n%s", run)
				}
				if mode == "plain" {
					plain = run
					return
				}
				if run.String() != plain.String() {
					t.Errorf("%s run differs from a plain run\n--- %s ---\n%s\n--- plain ---\n%s", mode, mode, run, plain)
				}
			})
		}
	}
}

// TestChangelog_OneEntryForTheRetiredFlag is story 491 test 7
// (criterion 8): the unreleased v1.26.0 section holds one entry for
// route by target, the follow rule, the retired flag accepted and
// ignored, and the pre-deploy checks for scripts that pass it. No other
// v1.26.0 entry is about these routes or the flag. The released v1.25.0
// section is not rewritten (TestChangelog_ReleasedSectionUnchanged).
func TestChangelog_OneEntryForTheRetiredFlag(t *testing.T) {
	b, err := os.ReadFile("../CHANGELOG.md")
	if err != nil {
		t.Fatalf("read CHANGELOG: %v", err)
	}
	current := changelogSection(t, string(b), "v1.26.0")
	if len(current) != 1 {
		t.Fatalf("v1.26.0 has %d entries about route selection, follow or the flag, want 1:\n%s", len(current), strings.Join(current, "\n\n"))
	}
	entry := current[0]
	for _, want := range []string{"--scoped", "RUNOS_SCOPED", "accepted and ignored", "pre-deploy checks", "scripts that pass the retired flag",
		"prepare-cli-deployment", "deployment-progress", "404", "403", "only when it finds blocking drift"} {
		if !strings.Contains(entry, want) {
			t.Errorf("the v1.26.0 entry does not say %q:\n%s", want, entry)
		}
	}
	// --app selects the VCS path only, never the upload preparation.
	if strings.Contains(entry, "An app id from `--app`") {
		t.Errorf("the entry names --app as a selector of the upload preparation route:\n%s", entry)
	}
}

// TestChangelog_ReleasedSectionUnchanged (criterion 8): the v1.25.0
// section equals the one released under tag v1.25.0.
func TestChangelog_ReleasedSectionUnchanged(t *testing.T) {
	tagged, err := exec.Command("git", "show", "v1.25.0:CHANGELOG.md").Output()
	if err != nil {
		t.Skipf("tag v1.25.0 is not readable here: %v", err)
	}
	b, err := os.ReadFile("../CHANGELOG.md")
	if err != nil {
		t.Fatalf("read CHANGELOG: %v", err)
	}
	if got, want := rawSection(t, string(b), "v1.25.0"), rawSection(t, string(tagged), "v1.25.0"); got != want {
		t.Errorf("the released v1.25.0 section was rewritten\n--- now ---\n%s\n--- released ---\n%s", got, want)
	}
}

// TestChangelog_NoDeployKeyClaimForStandaloneDiffOrSync is criterion 11
// (FCR 2898): no v1.26.0 entry says or implies that a key holding only
// the deploy permission can run standalone `runos apps diff` or `runos
// deploy sync`, and the secret entry says what names-only mode removes
// and what these two commands still need.
func TestChangelog_NoDeployKeyClaimForStandaloneDiffOrSync(t *testing.T) {
	b, err := os.ReadFile("../CHANGELOG.md")
	if err != nil {
		t.Fatalf("read CHANGELOG: %v", err)
	}
	section := rawSection(t, string(b), "v1.26.0")
	for _, overstated := range []string{
		"`runos deploy sync` reads it too. A credential that holds only the deploy permission on the app can now run every one of these checks.",
		"now work for a credential that may not read secret values, such as a deploy key",
	} {
		if strings.Contains(section, overstated) {
			t.Errorf("v1.26.0 still says %q", overstated)
		}
	}
	for _, want := range []string{
		"Names-only mode removes the need for the secret value read only.",
		"Standalone `runos apps diff` still needs its other reads",
		"standalone `runos deploy sync` still needs the cluster's app list",
		"still cannot run either command",
		// Criterion 10 ruling (question 485): what a deploy key in CI needs.
		"For a deploy key in CI: keep the `secretEnv:` entry in `runos.yaml`.",
		"A custom secret file that the entry names must exist on the runner.",
		"the deploy needs a server that keeps omitted env vars",
		"no `requires` entry owns",
	} {
		if !strings.Contains(section, want) {
			t.Errorf("v1.26.0 does not say %q", want)
		}
	}
}

// rawSection returns one version's section text, heading included.
func rawSection(t *testing.T, text, version string) string {
	t.Helper()
	start := strings.Index(text, "\n## "+version+"\n")
	if start < 0 {
		t.Fatalf("CHANGELOG has no %s section", version)
	}
	section := text[start+1:]
	if end := strings.Index(section[1:], "\n## "); end >= 0 {
		section = section[:end+1]
	}
	return section
}

// changelogSection returns the bullet entries of one version's section
// that mention the deploy routes, the progress follow or the flag.
func changelogSection(t *testing.T, text, version string) []string {
	t.Helper()
	var entries []string
	for _, line := range strings.Split(rawSection(t, text, version), "\n") {
		if !strings.HasPrefix(line, "- ") {
			continue
		}
		if strings.Contains(line, "--scoped") || strings.Contains(line, "deployment-progress") || strings.Contains(line, "prepare-cli-deployment") {
			entries = append(entries, line)
		}
	}
	return entries
}
