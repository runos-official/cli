package output

import (
	"encoding/json"
	"strings"
	"testing"
)

// renderMaintenanceData renders one response in text mode.
func renderMaintenanceData(t *testing.T, data []byte) string {
	t.Helper()
	return captureStdout(t, func() {
		if err := NewFormatter(false).Format(data, maintenanceOutputDef()); err != nil {
			t.Fatalf("format: %v", err)
		}
	})
}

// summaryLineValue returns the value printed on the summary line of a
// caption, and false when no line carries the caption.
func summaryLineValue(out, caption string) (string, bool) {
	for _, line := range strings.Split(out, "\n") {
		head, value, found := strings.Cut(line, ": ")
		if found && strings.TrimSpace(head) == caption {
			return value, true
		}
	}
	return "", false
}

// T1. Criterion 1. The summary prints first, before the account facts
// and the first cluster, and each count prints exactly as the server
// sent it, on the line of its own caption.
func TestMaintenanceSummaryPrintsFirstWithServerValues(t *testing.T) {
	data := readMaintenanceFixture(t, "verdicts-full.json")
	out := renderMaintenanceData(t, data)

	summaryAt := strings.Index(out, "Summary")
	clusterAt := strings.Index(out, "\nCluster ")
	factsAt := strings.Index(out, "generatedAt")
	if summaryAt != 0 {
		t.Errorf("the summary must open the output, found at %d\n--- output ---\n%s", summaryAt, out)
	}
	if clusterAt < 0 || factsAt < 0 || summaryAt > clusterAt || summaryAt > factsAt {
		t.Errorf("the summary must come before the account facts and the first cluster\n--- output ---\n%s", out)
	}

	summary := decodeFixtureAny(t, data)["summary"].(map[string]any)
	for _, caption := range maintenanceSummaryCaptions {
		want := summary[caption.key].(json.Number).String()
		got, found := summaryLineValue(out[:clusterAt], caption.caption)
		if !found {
			t.Errorf("no summary line for %s (caption %q)\n--- output ---\n%s", caption.key, caption.caption, out)
			continue
		}
		if got != want {
			t.Errorf("summary %s printed %q, the server sent %q", caption.key, got, want)
		}
	}
	// The eight counts of K4 must each have a caption. A missing one
	// would print under its raw field name and pass the loop above.
	for _, key := range []string{
		"nodesBehindOnSecurityUpdates", "nodesRebootPending", "nodesRebootDue", "nodesRebootOverdue",
		"longestRebootPendingSeconds", "nodesOfflineOrBlocked", "nodesStaleRun", "clustersBehindOnKubernetesPatch",
	} {
		if !summaryHasCaption(key) {
			t.Errorf("the K4 summary count %s has no caption", key)
		}
	}
}

func summaryHasCaption(key string) bool {
	for _, caption := range maintenanceSummaryCaptions {
		if caption.key == key {
			return true
		}
	}
	return false
}

func captionFor(t *testing.T, key string) string {
	t.Helper()
	for _, caption := range maintenanceSummaryCaptions {
		if caption.key == key {
			return caption.caption
		}
	}
	t.Fatalf("no caption for %s", key)
	return ""
}

// T2. Criterion 1 at the edges. An absent count prints the marker and
// never zero. A key this build does not know still prints. The count
// of clusters whose nodes could not be read prints only above zero, so
// a summary of zeros never hides such a cluster and never adds noise.
func TestMaintenanceSummaryEdges(t *testing.T) {
	cases := []struct {
		name    string
		mutate  func(summary map[string]any)
		key     string
		caption bool
		want    string
		absent  bool
	}{
		{"an absent count prints the marker", func(s map[string]any) { delete(s, "nodesRebootDue") },
			"nodesRebootDue", true, absentMarker, false},
		{"a null count prints the marker", func(s map[string]any) { s["nodesStaleRun"] = nil },
			"nodesStaleRun", true, absentMarker, false},
		{"an unknown key prints under its own name", func(s map[string]any) { s["nodesInAFutureState"] = json.Number("12") },
			"nodesInAFutureState", false, "12", false},
		{"unread clusters above zero print", func(s map[string]any) { s["clustersWithUnreadNodes"] = json.Number("2") },
			"clustersWithUnreadNodes", true, "2", false},
		{"unread clusters at zero do not print", func(s map[string]any) { s["clustersWithUnreadNodes"] = json.Number("0") },
			"clustersWithUnreadNodes", true, "", true},
		{"absent unread clusters do not print", func(s map[string]any) { delete(s, "clustersWithUnreadNodes") },
			"clustersWithUnreadNodes", true, "", true},
		{"a label sibling of a count prints in its place", func(s map[string]any) {
			s["longestRebootPendingSecondsLabel"] = "46 days"
		}, "longestRebootPendingSeconds", true, "46 days", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			envelope := decodeFixtureAny(t, readMaintenanceFixture(t, "verdicts-full.json"))
			tc.mutate(envelope["summary"].(map[string]any))
			out := renderMaintenanceData(t, encodeFixture(t, envelope))
			head := out[:strings.Index(out, "\nCluster ")]

			label := tc.key
			if tc.caption {
				label = captionFor(t, tc.key)
			}
			got, found := summaryLineValue(head, label)
			if tc.absent {
				if found {
					t.Errorf("%s must not print, got %q\n--- output ---\n%s", tc.key, got, head)
				}
				return
			}
			if !found || got != tc.want {
				t.Errorf("%s: got %q (line found %v), want %q\n--- output ---\n%s", tc.key, got, found, tc.want, head)
			}
		})
	}
}

// A response with no summary prints no summary block.
func TestMaintenanceSummaryAbsentPrintsNothing(t *testing.T) {
	envelope := decodeFixtureAny(t, readMaintenanceFixture(t, "verdicts-full.json"))
	delete(envelope, "summary")
	out := renderMaintenanceData(t, encodeFixture(t, envelope))
	if strings.Contains(out, "Summary") {
		t.Errorf("a response with no summary must print no summary block\n--- output ---\n%s", out)
	}
}
