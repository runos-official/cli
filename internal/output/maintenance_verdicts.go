package output

import (
	"fmt"
	"strings"
)

// maintenanceVerdictColumns is the node table of a response that
// carries server verdicts. The four facts of the older table that are
// not here (the two ages, the last successful run and the agent
// version) print in the node detail block, so a table of thirteen
// columns never has to fit a terminal.
//
// Each key names the raw field. The label rule runs before the table
// reads a cell, so a field with a label sibling shows the label.
var maintenanceVerdictColumns = []maintenanceColumn{
	{"NODE", "name"},
	{"STATUS", "nodeMaintenanceStatus"},
	{"SECURITY UPDATES", "securityUpdateCount"},
	{"REBOOT", "rebootPendingBand"},
	{"LAST RUN", "lastRunState"},
	{"STALE RUN", "staleRun"},
	{"AGENT STATE", "agentState"},
	{"AUTO INSTALL", "autoUpdate.applied"},
	{"DRIFT", "autoUpdate.drift"},
}

// oneLineClusterStates are the two cluster states that select the
// one-line layout of an unfiltered read. The comparison picks a layout
// and produces no word: the line prints the server's label and reason.
// Every other state, including one a later release adds, prints the
// full block.
var oneLineClusterStates = map[string]bool{"offline": true, "no_nodes": true}

// hiddenVerdictKeys do not print in the text view. `attention` is the
// filter tag list, and a labelled field already says each tag in words.
var hiddenVerdictKeys = []string{"attention"}

// hasMaintenanceVerdicts reports whether the response carries the
// server verdicts of contract K4: the account summary, or a cluster
// state on any cluster. The second marker covers a filtered response
// that carries no summary. Every other response keeps the older
// layout, so a server without verdicts renders exactly as before.
func hasMaintenanceVerdicts(envelope map[string]any, clusters []map[string]any) bool {
	if _, ok := envelope["summary"].(map[string]any); ok {
		return true
	}
	for _, cluster := range clusters {
		if _, ok := cluster["clusterState"]; ok {
			return true
		}
	}
	return false
}

// printMaintenanceVerdicts renders a response with server verdicts: the
// account summary first, then the account facts, then one block per
// cluster.
func printMaintenanceVerdicts(envelope map[string]any, clusters []map[string]any) {
	if printMaintenanceSummary(envelope) {
		fmt.Println()
	}
	facts := omitKeys(envelope, "summary", "clusters")
	wordFilterTag(facts)
	facts = labelObject(facts)
	dropUnsetFilter(facts)
	printIndentedObject(markedMap(facts), "")

	if len(clusters) == 0 {
		if responseFiltered(envelope, "") {
			fmt.Println("\nNo cluster matches the filter.")
		} else {
			fmt.Println("\nThis account has no clusters.")
		}
		return
	}
	// Under an attention filter a matching cluster prints in full, an
	// offline one too, so the reader sees the rows that matched.
	collapse := !responseFiltered(envelope, "attention")
	for _, cluster := range clusters {
		if collapse && oneLineClusterStates[stringValue(cluster["clusterState"])] {
			printOneLineCluster(cluster)
			continue
		}
		printVerdictCluster(cluster)
	}
}

// responseFiltered reports whether the response echoes a filter. With
// a key it checks that one filter field, and with "" any of them.
func responseFiltered(envelope map[string]any, key string) bool {
	filter, ok := envelope["filter"].(map[string]any)
	if !ok {
		return false
	}
	for name, value := range filter {
		if (key == "" || name == key) && maintenanceValue(value) != absentMarker {
			return true
		}
	}
	return false
}

// wordFilterTag replaces the attention tag of the echoed filter with the
// tag in words: underscores become spaces, so a tag that a later server
// adds still reads as words and the client holds no tag table. A filter
// that carries a non-empty label sibling is left alone, because the label
// rule prints the server's own words. The filter object is copied, never
// changed, and the layout choice keeps reading the raw tag.
func wordFilterTag(facts map[string]any) {
	filter, ok := facts["filter"].(map[string]any)
	if !ok {
		return
	}
	tag, isText := filter["attention"].(string)
	if !isText {
		return
	}
	if label, _ := filter["attention"+labelSuffix].(string); strings.TrimSpace(label) != "" {
		return
	}
	words := make(map[string]any, len(filter))
	for name, value := range filter {
		words[name] = value
	}
	words["attention"] = strings.ReplaceAll(tag, "_", " ")
	facts["filter"] = words
}

// dropUnsetFilter keeps only the filter fields that the read set. The
// server echoes an absent filter as null, and the absent marker would
// read as a missing fact rather than as no filter.
func dropUnsetFilter(facts map[string]any) {
	filter, ok := facts["filter"].(map[string]any)
	if !ok {
		return
	}
	set := make(map[string]any, len(filter))
	for name, value := range filter {
		if maintenanceValue(value) != absentMarker {
			set[name] = value
		}
	}
	if len(set) == 0 {
		delete(facts, "filter")
		return
	}
	facts["filter"] = set
}

// printOneLineCluster prints an offline or empty cluster as one line
// with the server's label and reason. When the server still sent node
// rows, the line counts them and names --json, so the text view never
// drops a fact silently.
func printOneLineCluster(cluster map[string]any) {
	labelled := labelObject(cluster)
	line := fmt.Sprintf("\nCluster %s (%s): %s. %s",
		maintenanceValue(cluster["name"]), maintenanceValue(cluster["cid"]),
		maintenanceValue(labelled["clusterState"]), maintenanceValue(labelled["clusterStateReason"]))
	switch rows := len(maintenanceNodes(cluster)); rows {
	case 0:
	case 1:
		line += " 1 node row not listed; run with --json to see it."
	default:
		line += fmt.Sprintf(" %d node rows not listed; run with --json to see them.", rows)
	}
	fmt.Println(line)
}

// printVerdictCluster prints the full block of one cluster: the cluster
// facts, the node table and one detail block per node, each after the
// label rule.
func printVerdictCluster(cluster map[string]any) {
	labelled := labelObject(cluster)
	fmt.Printf("\nCluster %s (%s)\n", maintenanceValue(labelled["name"]), maintenanceValue(labelled["cid"]))

	facts := omitKeys(labelled, append([]string{"name", "cid", "nodes"}, hiddenVerdictKeys...)...)
	nodesUnread := foldFailure(facts, "nodeRecordsFailure", "nodeRecordsDetail")
	if kubernetes, ok := facts["kubernetes"].(map[string]any); ok {
		foldFailure(kubernetes, "failure", "detail")
	}
	printIndentedObject(markedMap(facts), "  ")

	nodes := maintenanceNodes(labelled)
	if len(nodes) == 0 {
		// A failed read also sends no rows. Its failure line above
		// already says why, and "no nodes" would state a fact the
		// server did not send.
		if !nodesUnread {
			fmt.Println("\n  This cluster reports no nodes.")
		}
		return
	}
	fmt.Println()
	printMaintenanceNodeTable(nodes, maintenanceVerdictColumns)
	for _, node := range nodes {
		fmt.Printf("\n  Node %s (%s)\n", maintenanceValue(node["name"]), maintenanceValue(node["nid"]))
		printIndentedObject(markedMap(omitKeys(node, verdictDetailOmitKeys(node)...)), "    ")
	}
}

// verdictDetailOmitKeys names the node keys that the detail block
// leaves to the table. The table clips a cell at maxTextCellWidth, and
// a server label has no length bound, so a clipped cell also prints in
// full in the detail block.
func verdictDetailOmitKeys(node map[string]any) []string {
	keys := make([]string, 0, len(maintenanceVerdictColumns)+1+len(hiddenVerdictKeys))
	for _, column := range maintenanceVerdictColumns {
		cell := maintenanceValue(getNestedValue(node, column.key))
		if truncateCell(cell, maxTextCellWidth) == cell {
			keys = append(keys, column.key)
		}
	}
	keys = append(keys, "nid")
	return append(keys, hiddenVerdictKeys...)
}

// foldFailure applies the failure rule of the objective plan to one
// object of a labelled copy. A null failure prints no line. A failure
// object prints once, as its sentence with its trace id, and the plain
// detail sentence beside it is dropped because it repeats the failure.
// The machine reason does not print in the text view. It reports
// whether the object carried a failure object.
func foldFailure(obj map[string]any, failureKey, detailKey string) bool {
	value, present := obj[failureKey]
	if !present {
		return false
	}
	if value == nil {
		delete(obj, failureKey)
		return false
	}
	failure, ok := value.(map[string]any)
	if !ok {
		return false
	}
	text := maintenanceValue(failure["sentence"])
	if trace := maintenanceValue(failure["traceId"]); trace != absentMarker {
		text += " (trace id " + trace + ")"
	}
	obj[failureKey] = text
	delete(obj, detailKey)
	return true
}
