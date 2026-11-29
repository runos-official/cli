package cmd

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/apps"
)

func namesOnlyReport(secret apps.SectionDiff) *apps.DiffReport {
	return &apps.DiffReport{
		CID: "k1", AppID: "ab123", AppName: "demo",
		YAML:        apps.SectionDiff{Status: apps.StatusInSync},
		Env:         apps.SectionDiff{Status: apps.StatusInSync},
		SecretFiles: apps.SecretFilesDiff{Status: apps.StatusInSync},
		Overrides:   apps.OverridesDiff{Status: apps.StatusInSync},
		SecretEnv:   secret,
	}
}

// TestPrintDiffReport_NamesOnly is story 489 criterion 3 for the text
// and JSON output: the "not compared" sentence is present, the key
// names are printed, and no "in sync" statement covers secretEnv.
func TestPrintDiffReport_NamesOnly(t *testing.T) {
	cases := []struct {
		name      string
		secret    apps.SectionDiff
		wantLines []string
		wantLast  string
	}{
		{
			name:      "key drift",
			secret:    apps.SectionDiff{Status: apps.StatusDrift, ServerOnlyKeys: []string{"API_TOKEN"}, LocalOnlyKeys: []string{"LOCAL_ONLY"}},
			wantLines: []string{"On the server, not in the local file: API_TOKEN", "In the local file, not on the server: LOCAL_ONLY"},
			wantLast:  "Drift detected.",
		},
		{
			name:      "keys match",
			secret:    apps.SectionDiff{Status: apps.StatusKeysMatch},
			wantLines: []string{"keys match", "The secret key names match."},
			wantLast:  "No drift in compared sections. " + secretValuesNotComparedSentence,
		},
		{
			name:      "names unavailable",
			secret:    apps.SectionDiff{Status: apps.StatusNamesUnavailable},
			wantLines: []string{"names unavailable", "secret keys were not compared either"},
			wantLast:  "No drift in compared sections. " + secretValuesNotComparedSentence,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := namesOnlyReport(tc.secret)
			out := captureStdout(t, func() { printDiffReport(r) })
			if !strings.Contains(out, secretValuesNotComparedSentence) {
				t.Errorf("output lacks the not-compared sentence:\n%s", out)
			}
			for _, want := range tc.wantLines {
				if !strings.Contains(out, want) {
					t.Errorf("output lacks %q:\n%s", want, out)
				}
			}
			for _, line := range strings.Split(out, "\n") {
				if strings.HasPrefix(line, "In sync:") && strings.Contains(line, "secretEnv") {
					t.Errorf("an in-sync line covers secretEnv: %q", line)
				}
			}
			if got := driftSummaryLine(r); got != tc.wantLast {
				t.Errorf("summary = %q, want %q", got, tc.wantLast)
			}
			b, _ := json.Marshal(r)
			if !strings.Contains(string(b), `"secretValuesCompared":false`) {
				t.Errorf("--json lacks secretValuesCompared:false: %s", b)
			}
		})
	}
}

// TestPrintDiffReport_ValuesComparedUnchanged pins today's text for a
// value-compared in-sync secret section.
func TestPrintDiffReport_ValuesComparedUnchanged(t *testing.T) {
	r := namesOnlyReport(apps.SectionDiff{Status: apps.StatusInSync})
	r.SecretValuesCompared = true
	out := captureStdout(t, func() { printDiffReport(r) })
	if !strings.Contains(out, "In sync: yaml, secretEnv, env") {
		t.Errorf("value-compared in-sync output changed:\n%s", out)
	}
	if strings.Contains(out, secretValuesNotComparedSentence) {
		t.Errorf("value-compared output says values were not compared:\n%s", out)
	}
	if got := driftSummaryLine(r); got != "No drift." {
		t.Errorf("summary = %q, want %q", got, "No drift.")
	}
}
