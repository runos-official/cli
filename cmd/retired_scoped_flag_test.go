package cmd

import (
	"os"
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

// changelogSection returns the bullet entries of one version's section
// that mention the deploy routes, the progress follow or the flag.
func changelogSection(t *testing.T, text, version string) []string {
	t.Helper()
	start := strings.Index(text, "\n## "+version+"\n")
	if start < 0 {
		t.Fatalf("CHANGELOG has no %s section", version)
	}
	section := text[start+1:]
	if end := strings.Index(section[1:], "\n## "); end >= 0 {
		section = section[:end+1]
	}
	var entries []string
	for _, line := range strings.Split(section, "\n") {
		if !strings.HasPrefix(line, "- ") {
			continue
		}
		if strings.Contains(line, "--scoped") || strings.Contains(line, "deployment-progress") || strings.Contains(line, "prepare-cli-deployment") {
			entries = append(entries, line)
		}
	}
	return entries
}

// TestChangelog_OneEntryForTheRetiredFlag is story 491 test 7
// (criterion 8). v1.25.0 shipped with the flag, so its section keeps one
// accurate entry for what it shipped, and none of the contradicting
// entries. The open v1.26.0 section holds the one entry for the end
// state: route by target, the follow rule, the pre-deploy checks for
// scripts that pass the flag, and the flag accepted and ignored.
func TestChangelog_OneEntryForTheRetiredFlag(t *testing.T) {
	b, err := os.ReadFile("../CHANGELOG.md")
	if err != nil {
		t.Fatalf("read CHANGELOG: %v", err)
	}
	text := string(b)

	old := changelogSection(t, text, "v1.25.0")
	if len(old) != 1 {
		t.Fatalf("v1.25.0 has %d entries about route selection, follow or the flag, want 1:\n%s", len(old), strings.Join(old, "\n\n"))
	}
	for _, stale := range []string{"NOT automatically selected", "now prepares a CLI-upload deployment for an already-linked app", "fall back to the previous general-purpose follow"} {
		if strings.Contains(old[0], stale) {
			t.Errorf("v1.25.0 still says %q", stale)
		}
	}
	if !strings.Contains(old[0], "v1.26.0 retires this flag") {
		t.Errorf("the v1.25.0 entry does not point at the retirement:\n%s", old[0])
	}

	current := changelogSection(t, text, "v1.26.0")
	if len(current) != 1 {
		t.Fatalf("v1.26.0 has %d entries about route selection, follow or the flag, want 1:\n%s", len(current), strings.Join(current, "\n\n"))
	}
	for _, want := range []string{"--scoped", "RUNOS_SCOPED", "accepted and ignored", "pre-deploy checks", "scripts that pass the retired flag", "prepare-cli-deployment", "deployment-progress", "404 or 403"} {
		if !strings.Contains(current[0], want) {
			t.Errorf("the v1.26.0 entry does not say %q:\n%s", want, current[0])
		}
	}
}
