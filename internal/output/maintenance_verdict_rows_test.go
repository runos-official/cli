package output

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// Rework of story 577, findings 2086 and 2089. A cluster whose node
// records could not be read carries no node rows. The text view must
// say that the read failed, never that the cluster has no nodes. A
// cluster that the server read and found empty still says so.
func TestMaintenanceVerdictsUnreadNodeListIsNotAnEmptyCluster(t *testing.T) {
	const noNodes = "This cluster reports no nodes."
	const failure = "RunOS could not read the node records of this cluster."
	cases := []struct {
		name        string
		clearFail   bool
		wantNoNodes bool
	}{
		{"node records could not be read", false, false},
		{"node records read and empty", true, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			envelope := decodeFixtureAny(t, readMaintenanceFixture(t, "verdicts-full.json"))
			for _, item := range envelope["clusters"].([]any) {
				cluster := item.(map[string]any)
				if cluster["name"] == "cluster-failing" && tc.clearFail {
					cluster["nodeRecordsFailure"] = nil
					delete(cluster, "nodeRecordsDetail")
				}
			}
			out := renderMaintenanceData(t, encodeFixture(t, envelope))
			section, start := clusterSection(out, "cluster-failing")
			if start < 0 {
				t.Fatalf("cluster-failing did not print\n--- output ---\n%s", out)
			}
			text := strings.Join(section, "\n")
			if got := strings.Contains(text, noNodes); got != tc.wantNoNodes {
				t.Errorf("%q printed: %v, want %v\n--- section ---\n%s", noNodes, got, tc.wantNoNodes, text)
			}
			if got := strings.Contains(text, failure); got == tc.clearFail {
				t.Errorf("the failure sentence printed: %v, want %v\n--- section ---\n%s", got, !tc.clearFail, text)
			}
		})
	}
}

// Rework of story 577, finding 2088. The node table clips a cell at
// maxTextCellWidth runes. A server label longer than that must still
// print in full, in the node detail. A label that fits the table
// prints once, in the table only.
func TestMaintenanceVerdictsKeepALongServerLabelInFull(t *testing.T) {
	const long = "A label from a later release that is far longer than one table cell"
	if utf8.RuneCountInString(long) <= maxTextCellWidth {
		t.Fatalf("the invented label must exceed %d runes", maxTextCellWidth)
	}
	cases := []struct {
		labelKey  string
		nested    string
		detailKey string
	}{
		{"nodeMaintenanceStatusLabel", "", "nodeMaintenanceStatus"},
		{"rebootPendingBandLabel", "", "rebootPendingBand"},
		{"lastRunStateLabel", "", "lastRunState"},
		{"staleRunLabel", "", "staleRun"},
		{"agentStateLabel", "", "agentState"},
		{"appliedLabel", "autoUpdate", "applied"},
	}
	for _, tc := range cases {
		t.Run(tc.labelKey, func(t *testing.T) {
			envelope := decodeFixtureAny(t, readMaintenanceFixture(t, "verdicts-full.json"))
			alpha := envelope["clusters"].([]any)[0].(map[string]any)
			node := alpha["nodes"].([]any)[0].(map[string]any)
			target := node
			if tc.nested != "" {
				target = node[tc.nested].(map[string]any)
			}
			target[tc.labelKey] = long
			out := renderMaintenanceData(t, encodeFixture(t, envelope))

			name := node["name"].(string)
			got, found := nodeDetailValue(out, name, tc.detailKey)
			if !found || got != long {
				t.Errorf("node %s detail %s: got %q (found %v), the server sent %q\n--- output ---\n%s",
					name, tc.detailKey, got, found, long, out)
			}
			// The row of the node still prints, with the clipped label.
			nodeTableCells(t, out, name)
		})
	}

	// A label that fits stays in the table and does not repeat in the
	// detail block.
	out := renderMaintenanceFixture(t, "verdicts-full.json")
	for _, key := range []string{"nodeMaintenanceStatus", "rebootPendingBand", "lastRunState", "staleRun", "agentState"} {
		if got, found := nodeDetailValue(out, "alpha-node-one", key); found {
			t.Errorf("a label that fits the table repeated in the detail: %s = %q", key, got)
		}
	}
}
