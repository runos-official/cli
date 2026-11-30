package output

import (
	"encoding/json"
	"fmt"
	"sort"
)

// summaryCaption names one account summary count for a reader. A
// caption is layout, like a column header, so this client owns it. The
// value is the server's, and this client prints it as sent.
type summaryCaption struct {
	key     string
	caption string
}

// maintenanceSummaryCaptions fixes the order of the account summary of
// contract K4. The captions claim no relation between the counts: the
// server defines which nodes each count includes.
var maintenanceSummaryCaptions = []summaryCaption{
	{"nodesTotal", "Nodes"},
	{"nodesBehindOnSecurityUpdates", "Nodes with security updates waiting"},
	{"nodesRebootPending", "Nodes with a reboot pending"},
	{"nodesRebootDue", "Nodes with a reboot due"},
	{"nodesRebootOverdue", "Nodes with a reboot overdue"},
	{"longestRebootPendingSeconds", "Longest reboot wait (seconds)"},
	{"nodesOfflineOrBlocked", "Nodes offline or blocked"},
	{"nodesStaleRun", "Nodes with no recent package run"},
	{"clustersBehindOnKubernetesPatch", "Clusters behind on their Kubernetes patch"},
	{"clustersWithUnreadNodes", "Clusters whose nodes could not be read"},
}

// unreadClustersKey prints only when it is not zero. The plan of the
// objective rules it so: a summary of zeros must never hide a cluster
// that could not be read, and a zero adds a line that says nothing.
const unreadClustersKey = "clustersWithUnreadNodes"

// printMaintenanceSummary prints the account summary block, and prints
// nothing when the response carries no summary object.
//
// A known count that the server did not send prints the absent marker,
// never zero. A key this build does not know prints after the known
// ones under its server field name, so a count a later release adds
// reaches the reader without a CLI change.
func printMaintenanceSummary(envelope map[string]any) bool {
	raw, ok := envelope["summary"].(map[string]any)
	if !ok {
		return false
	}
	summary := labelObject(raw)

	type summaryLine struct{ caption, value string }
	lines := make([]summaryLine, 0, len(summary)+len(maintenanceSummaryCaptions))
	known := make(map[string]bool, len(maintenanceSummaryCaptions))
	for _, caption := range maintenanceSummaryCaptions {
		known[caption.key] = true
		value, present := summary[caption.key]
		if caption.key == unreadClustersKey && (!present || isZeroNumber(value)) {
			continue
		}
		lines = append(lines, summaryLine{caption.caption, maintenanceValue(value)})
	}
	extra := make([]string, 0, len(summary))
	for key := range summary {
		if !known[key] {
			extra = append(extra, key)
		}
	}
	sort.Strings(extra)
	for _, key := range extra {
		lines = append(lines, summaryLine{key, maintenanceValue(summary[key])})
	}

	width := 0
	for _, line := range lines {
		width = max(width, len(line.caption))
	}
	fmt.Println("Summary")
	for _, line := range lines {
		fmt.Printf("  %-*s: %s\n", width, line.caption, line.value)
	}
	return true
}

func isZeroNumber(value any) bool {
	number, ok := value.(json.Number)
	if !ok {
		return false
	}
	parsed, err := number.Float64()
	return err == nil && parsed == 0
}
