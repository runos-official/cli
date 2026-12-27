package output

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/runos-official/cli/internal/manifest"
)

// absentMarker is what a cell prints when the server reported no value
// for it. An empty cell reads as nothing-wrong, and this view exists to
// remove that reading. The marker is bracketed and lower case, so no
// reader can take a gap for a word the server derived.
const absentMarker = "(not reported)"

// maintenanceColumn is one node-table column. The header is layout, so
// this client owns it. The value is the server's, so this client never
// maps it, defaults it or compares it.
type maintenanceColumn struct {
	header string
	key    string
}

// maintenanceNodeColumns fixes the node-table column order. The server
// manifest declares one output field for this command, `clusters`, so
// it names no node field and the order has to live here.
//
// Every value is printed as the server sent it. The two age columns
// carry seconds, which is the unit the server derives and sends, so the
// header names the unit and this client does no arithmetic.
var maintenanceNodeColumns = []maintenanceColumn{
	{"NODE", "name"},
	{"STATUS", "nodeMaintenanceStatusLabel"},
	{"LAST BOOT AGE (S)", "lastBootAgeSeconds"},
	{"REBOOT PENDING AGE (S)", "rebootPendingAgeSeconds"},
	{"SECURITY UPDATES", "securityUpdateCount"},
	{"LAST SUCCESSFUL RUN", "lastSuccessfulMaintenanceRunAt"},
	{"AGENT VERSION", "nodeAgentVersion"},
	{"AGENT STATE", "agentStateLabel"},
	{"AUTO UPDATE UNITS", "autoUpdateUnitState"},
}

// formatMaintenanceView renders the account maintenance read endpoint:
// one block per cluster, the cluster facts, a node table and a detail
// block per node. It reports false for every other response, so each
// existing command keeps the output it has today.
//
// The manifest output definition is not read. The entry declares the
// single field `clusters`, so it can neither name a column nor order
// one, and a branch that read it would never run.
func (f *Formatter) formatMaintenanceView(data []byte, _ *manifest.Output) (bool, error) {
	envelope, ok := decodeJSONObject(data)
	if !ok {
		return false, nil
	}
	clusters, ok := maintenanceClusters(envelope)
	if !ok {
		return false, nil
	}

	if hasMaintenanceVerdicts(envelope, clusters) {
		printMaintenanceVerdicts(envelope, clusters)
		return true, nil
	}

	// The account-level facts, by the server's own field names. Every
	// key but the cluster array prints, so a field a later release adds
	// reaches the reader without a CLI change.
	printIndentedObject(markedMap(omitKeys(envelope, "clusters")), "")
	if len(clusters) == 0 {
		fmt.Println("\nThis account has no clusters.")
		return true, nil
	}
	for _, cluster := range clusters {
		printMaintenanceCluster(cluster)
	}
	return true, nil
}

// maintenanceClusters reports the cluster array when the response is
// this view's, and reports false otherwise.
//
// DETECTION IS BY SHAPE, never by the command path, which copies the
// teardown hook beside it. Two keys engage the hook: a top-level
// `generatedAt`, and a top-level `clusters` that is an array or null. The
// first key is what carries the discrimination. An element that is not an
// object is skipped, so it costs no other cluster its table (FCR 1997).
// `clusters/list` also answers `{"clusters":[...]}`, including an empty
// list, and it does not carry `generatedAt`.
//
// THE NODE ARRAY IS DELIBERATELY NOT REQUIRED HERE, and that is a
// correction. Requiring it in every element added no discrimination
// power, because `generatedAt` already separates this view from
// `clusters/list`. What it did add was a total failure: one cluster that
// omitted its node array, or sent it as null, dropped the WHOLE account
// to the generic renderer, which prints "[2 entries]" for the node list
// and an empty cell for every absent fact. A healthy cluster degraded
// with the deviant one, silently. A deviant cluster is now a rendering
// case, not a detection case: printMaintenanceCluster says the cluster
// reports no nodes and every other cluster keeps its table.
func maintenanceClusters(envelope map[string]any) ([]map[string]any, bool) {
	if _, present := envelope["generatedAt"]; !present {
		return nil, false
	}
	raw, present := envelope["clusters"]
	if !present {
		return nil, false
	}
	list, ok := raw.([]any)
	if !ok {
		return nil, raw == nil
	}
	clusters := make([]map[string]any, 0, len(list))
	for _, item := range list {
		if cluster, ok := item.(map[string]any); ok {
			clusters = append(clusters, cluster)
		}
	}
	return clusters, true
}

// printMaintenanceCluster prints one cluster block: the heading, the
// cluster facts, the node table, then one detail block per node.
func printMaintenanceCluster(cluster map[string]any) {
	fmt.Printf("\nCluster %s (%s)\n",
		maintenanceValue(cluster["name"]), maintenanceValue(cluster["cid"]))

	// The heading already carries the identity, and the node array has
	// its own table, so those three keys are the only ones left out.
	// Everything else prints under its server field name, including the
	// nested cluster agent, Kubernetes and automatic-update-unit facts.
	printIndentedObject(markedMap(omitKeys(cluster, "name", "cid", "nodes")), "  ")

	nodes := maintenanceNodes(cluster)
	if len(nodes) == 0 {
		fmt.Println("\n  This cluster reports no nodes.")
		return
	}

	fmt.Println()
	printMaintenanceNodeTable(nodes, maintenanceNodeColumns)
	for _, node := range nodes {
		fmt.Printf("\n  %s\n", maintenanceNodeHeading(node))
		printIndentedObject(markedMap(omitKeys(node, maintenanceDetailOmitKeys(maintenanceNodeColumns)...)), "    ")
	}
}

func maintenanceNodes(cluster map[string]any) []map[string]any {
	list, _ := cluster["nodes"].([]any)
	nodes := make([]map[string]any, 0, len(list))
	for _, item := range list {
		if node, ok := item.(map[string]any); ok {
			nodes = append(nodes, withNodeLabel(node))
		}
	}
	return nodes
}

// withNodeLabel returns node, or a copy whose name is the node id when it has no stored name. A
// node without a name is not a missing fact, and the Console shows the id too (FCR 2081). The
// hostname is never the name; the detail block prints it under its own key.
func withNodeLabel(node map[string]any) map[string]any {
	if maintenanceValue(node["name"]) != absentMarker || maintenanceValue(node["nid"]) == absentMarker {
		return node
	}
	labelled := omitKeys(node)
	labelled["name"] = node["nid"]
	return labelled
}

// maintenanceNodeHeading is the title of a node's detail block. A node shown by its id does not
// repeat it.
func maintenanceNodeHeading(node map[string]any) string {
	name, nid := maintenanceValue(node["name"]), maintenanceValue(node["nid"])
	if name == nid && nid != absentMarker {
		return "Node " + nid
	}
	return fmt.Sprintf("Node %s (%s)", name, nid)
}

// printMaintenanceNodeTable prints the node rows as one aligned table
// of the given columns. A column is sized to its widest cell, and a
// long cell truncates, the same way the generic array renderer treats a
// wide value.
func printMaintenanceNodeTable(nodes []map[string]any, columns []maintenanceColumn) {
	cells := make([][]string, 0, len(nodes))
	widths := make([]int, len(columns))
	for i, column := range columns {
		widths[i] = len(column.header)
	}
	for _, node := range nodes {
		row := make([]string, len(columns))
		for i, column := range columns {
			row[i] = truncateCell(maintenanceValue(getNestedValue(node, column.key)), maxTextCellWidth)
			if len(row[i]) > widths[i] {
				widths[i] = len(row[i])
			}
		}
		cells = append(cells, row)
	}

	header := "  "
	for i, column := range columns {
		header += fmt.Sprintf("%-*s  ", widths[i], column.header)
	}
	header = strings.TrimRight(header, " ")
	fmt.Println(header)
	fmt.Println("  " + strings.Repeat("-", len(header)-2))
	for _, row := range cells {
		line := "  "
		for i, cell := range row {
			line += fmt.Sprintf("%-*s  ", widths[i], cell)
		}
		fmt.Println(strings.TrimRight(line, " "))
	}
}

// maintenanceDetailOmitKeys names the node keys the table already
// shows, plus the identifier in the detail heading. The detail block
// prints every remaining key, so a field a later release adds shows up
// without a CLI change and no server fact is ever dropped. A dotted
// column key names a field inside a nested object, and that object
// still prints whole in the detail block.
func maintenanceDetailOmitKeys(columns []maintenanceColumn) []string {
	keys := make([]string, 0, len(columns)+1)
	for _, column := range columns {
		keys = append(keys, column.key)
	}
	return append(keys, "nid")
}

func omitKeys(obj map[string]any, keys ...string) map[string]any {
	drop := make(map[string]bool, len(keys))
	for _, key := range keys {
		drop[key] = true
	}
	kept := make(map[string]any, len(obj))
	for key, value := range obj {
		if !drop[key] {
			kept[key] = value
		}
	}
	return kept
}

// maintenanceValue renders one server value for display. An absent,
// null or empty value becomes the absent marker. A present value is
// rendered by the package's own value formatter, so this view prints a
// string, a number and a list the same way every other command does.
//
// This function holds no word list, no comparison and no default word:
// it either prints what the server sent or says nothing was reported.
func maintenanceValue(value any) string {
	if value == nil {
		return absentMarker
	}
	switch typed := value.(type) {
	case string:
		if strings.TrimSpace(typed) == "" {
			return absentMarker
		}
	case []any:
		if len(typed) == 0 {
			return absentMarker
		}
	case map[string]any:
		if len(typed) == 0 {
			return absentMarker
		}
	case json.Number:
		return typed.String()
	}
	rendered := formatValueWithIndent(value, 0)
	if strings.TrimSpace(rendered) == "" {
		return absentMarker
	}
	return LogText(os.Stdout, rendered)
}

// markedMap rewrites a decoded response so every leaf carries a
// printable value, and the absent marker stands where the server
// reported nothing. The block renderers print an empty string for a
// null leaf, which is the blank cell this view must never show.
func markedMap(obj map[string]any) map[string]any {
	marked := make(map[string]any, len(obj))
	for key, value := range obj {
		marked[key] = markedValue(value)
	}
	return marked
}

func markedValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		if len(typed) == 0 {
			return absentMarker
		}
		return markedMap(typed)
	case []any:
		if len(typed) == 0 {
			return absentMarker
		}
		marked := make([]any, 0, len(typed))
		for _, item := range typed {
			marked = append(marked, markedValue(item))
		}
		return marked
	}
	return maintenanceValue(value)
}
