package output

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

// The verdict path renders a response of contract K4: an account
// summary, a cluster state and a label sibling for each state field.
// Fixture provenance: testdata/maintenance/PROVENANCE.md.

// withAttentionFilter returns the fixture as a response to a read with
// an attention filter.
func withAttentionFilter(t *testing.T, data []byte, tag string) []byte {
	t.Helper()
	envelope := decodeFixtureAny(t, data)
	envelope["filter"] = map[string]any{"cid": nil, "attention": tag}
	return encodeFixture(t, envelope)
}

// printedValues splits text output into the values a reader sees: the
// part after the first ": " of a key line, and each cell of a table row.
func printedValues(out string) []string {
	var values []string
	for _, line := range strings.Split(out, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if _, value, found := strings.Cut(trimmed, ": "); found {
			values = append(values, strings.TrimSpace(value))
			continue
		}
		values = append(values, maintenanceColumnGap.Split(trimmed, -1)...)
	}
	return values
}

// T3. Criterion 2. Every raw value of a key with a label sibling is
// replaced by a unique marker. No marker may reach the text output, in
// an unfiltered read and in a read with an attention filter. The
// cluster state keeps its value because it selects the layout; T4
// covers it.
func TestMaintenanceVerdictsPrintNoRawValueOfALabelledKey(t *testing.T) {
	for _, filtered := range []bool{false, true} {
		t.Run(fmt.Sprintf("attention filter %v", filtered), func(t *testing.T) {
			envelope := decodeFixtureAny(t, readMaintenanceFixture(t, "verdicts-full.json"))
			if filtered {
				envelope["filter"] = map[string]any{"cid": nil, "attention": "reboot_overdue"}
			}
			replaced := 0
			labelledKeyPaths(envelope, func(obj map[string]any, key string) {
				if key == "clusterState" {
					return
				}
				replaced++
				obj[key] = fmt.Sprintf("RAW-VALUE-MARKER-%03d", replaced)
			})
			if replaced < 40 {
				t.Fatalf("the fixture carries only %d labelled keys; it no longer exercises the rule", replaced)
			}
			out := renderMaintenanceData(t, encodeFixture(t, envelope))
			if found := regexp.MustCompile(`RAW-VALUE-MARKER-\d+`).FindAllString(out, -1); len(found) > 0 {
				t.Errorf("the text view printed the raw value of a labelled key: %v\n--- output ---\n%s", found, out)
			}
		})
	}
}

// T4. Criterion 2 with the unchanged fixture. No printed value equals a
// raw string value of a labelled key, the cluster state included.
func TestMaintenanceVerdictsPrintedValuesAreNeverRawStates(t *testing.T) {
	data := readMaintenanceFixture(t, "verdicts-full.json")
	raw := map[string]bool{}
	labelledKeyPaths(decodeFixtureAny(t, data), func(obj map[string]any, key string) {
		if text, ok := obj[key].(string); ok {
			raw[text] = true
		}
	})
	for _, probe := range [][]byte{data, withAttentionFilter(t, data, "reboot_overdue")} {
		out := renderMaintenanceData(t, probe)
		for _, value := range printedValues(out) {
			if raw[value] {
				t.Errorf("the text view printed the raw state value %q\n--- output ---\n%s", value, out)
			}
		}
	}
}

// T5. Criterion 3. Invented state values with invented labels, and an
// invented labelled field, print their labels with no code change. An
// invented cluster state prints the full block.
func TestMaintenanceVerdictsPrintInventedLabels(t *testing.T) {
	out := renderMaintenanceFixture(t, "verdicts-invented.json")
	for _, want := range []string{
		"A cluster state from a later release",
		"A Kubernetes label from a later release",
		"A status label from a later release",
		"A reboot band from a later release",
		"A run state from a later release",
		"A stale-run label from a later release",
		"An agent state from a later release",
		"A unit label from a later release",
		"An applied value from a later release",
		"A pending reason from a later release",
		"A field label from a later release",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the invented label %q did not print\n--- output ---\n%s", want, out)
		}
	}
	for _, rawValue := range []string{"quarantined", "a_status_from_later", "imminent", "rolled_back", "paused", "a_window_from_later"} {
		for _, value := range printedValues(out) {
			if value == rawValue {
				t.Errorf("the invented raw value %q printed instead of its label", rawValue)
			}
		}
	}
	// An unknown cluster state is not one of the two one-line states,
	// so the cluster prints its node table and node detail.
	if !lineWithBoth(out, "invented-node", "A reboot band from a later release") {
		t.Errorf("the cluster with an invented state lost its node table\n--- output ---\n%s", out)
	}
	if !strings.Contains(out, "Node invented-node (nh001)") {
		t.Errorf("the cluster with an invented state lost its node detail\n--- output ---\n%s", out)
	}
	if got, found := summaryLineValue(out, "nodesInQuarantine"); !found || got != "11" {
		t.Errorf("an unknown summary key must print under its name; got %q\n--- output ---\n%s", got, out)
	}
}

// clusterSection returns the lines from the heading of one cluster up
// to the next cluster heading, and the index of the heading line.
func clusterSection(out, name string) ([]string, int) {
	lines := strings.Split(out, "\n")
	start := -1
	for i, line := range lines {
		if strings.HasPrefix(line, "Cluster "+name+" ") {
			start = i
			break
		}
	}
	if start < 0 {
		return nil, -1
	}
	end := len(lines)
	for i := start + 1; i < len(lines); i++ {
		if strings.HasPrefix(lines[i], "Cluster ") {
			end = i
			break
		}
	}
	return lines[start:end], start
}

// T6. Criterion 4. An offline cluster and a cluster with no nodes each
// print as one line with the server label and reason, with no node
// table and no detail. The offline line counts the rows it does not
// list, so the text view drops no fact silently.
func TestMaintenanceVerdictsCollapseOfflineAndEmptyClusters(t *testing.T) {
	out := renderMaintenanceFixture(t, "verdicts-full.json")
	cases := []struct {
		name, label, reason string
		hiddenRows          int
	}{
		{"cluster-offline", "Offline", "No node agent of this cluster is connected to RunOS.", 2},
		{"cluster-empty", "No nodes", "This cluster has no nodes.", 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			section, _ := clusterSection(out, tc.name)
			if section == nil {
				t.Fatalf("no line for %s\n--- output ---\n%s", tc.name, out)
			}
			for _, line := range section[1:] {
				if strings.TrimSpace(line) != "" {
					t.Errorf("%s must print as one line; extra line %q\n--- output ---\n%s", tc.name, line, out)
				}
			}
			line := section[0]
			if !strings.Contains(line, tc.label) || !strings.Contains(line, tc.reason) {
				t.Errorf("the line of %s must carry the label %q and the reason %q: %q", tc.name, tc.label, tc.reason, line)
			}
			if tc.hiddenRows > 0 {
				if !strings.Contains(line, fmt.Sprintf("%d node rows not listed", tc.hiddenRows)) || !strings.Contains(line, "--json") {
					t.Errorf("the line of %s must count the rows it does not list and name --json: %q", tc.name, line)
				}
			} else if strings.Contains(line, "not listed") {
				t.Errorf("the line of %s claims rows it does not have: %q", tc.name, line)
			}
		})
	}
	for _, hidden := range []string{"offline-node-one", "offline-node-two", "The cluster did not answer.",
		"This cluster has no nodes, so it has no Kubernetes version to report."} {
		if strings.Contains(out, hidden) {
			t.Errorf("a one-line cluster printed its detail %q\n--- output ---\n%s", hidden, out)
		}
	}
}

// Amendment A9. Under an attention filter every matching cluster prints
// in full, an offline one too.
func TestMaintenanceVerdictsAttentionFilterPrintsOfflineClusterInFull(t *testing.T) {
	out := renderMaintenanceData(t, withAttentionFilter(t, readMaintenanceFixture(t, "verdicts-full.json"), "reboot_overdue"))
	section, _ := clusterSection(out, "cluster-offline")
	if section == nil {
		t.Fatalf("no block for the offline cluster\n--- output ---\n%s", out)
	}
	block := strings.Join(section, "\n")
	for _, want := range []string{"Offline", "No node agent of this cluster is connected to RunOS.", "offline-node-two", "Node offline-node-one (ne001)"} {
		if !strings.Contains(block, want) {
			t.Errorf("the filtered offline cluster must print in full; missing %q\n--- block ---\n%s", want, block)
		}
	}
	if strings.Contains(block, "not listed") {
		t.Errorf("a filtered read must not collapse a cluster\n--- block ---\n%s", block)
	}
}

// A filtered read that matches no cluster says so, and does not claim
// that the account has no clusters.
func TestMaintenanceVerdictsFilteredReadWithNoMatch(t *testing.T) {
	envelope := decodeFixtureAny(t, readMaintenanceFixture(t, "verdicts-full.json"))
	envelope["filter"] = map[string]any{"cid": nil, "attention": "reboot_overdue"}
	envelope["clusters"] = []any{}
	out := renderMaintenanceData(t, encodeFixture(t, envelope))
	if !strings.Contains(out, "No cluster matches the filter.") || strings.Contains(out, "has no clusters") {
		t.Errorf("a filtered read with no match must say that no cluster matches\n--- output ---\n%s", out)
	}

	if !strings.Contains(out, "attention: reboot overdue") || strings.Contains(out, "cid      : "+absentMarker) {
		t.Errorf("a filtered read must echo the filter it used, and only that\n--- output ---\n%s", out)
	}

	envelope["filter"] = map[string]any{"cid": nil, "attention": nil}
	out = renderMaintenanceData(t, encodeFixture(t, envelope))
	if !strings.Contains(out, "This account has no clusters.") {
		t.Errorf("an unfiltered read with no cluster must say the account has none\n--- output ---\n%s", out)
	}
	if strings.Contains(out, "filter") {
		t.Errorf("an unfiltered read must print no filter line\n--- output ---\n%s", out)
	}
}

// nodeTableCells maps each column header of the node table to the cell
// on the row of one node.
func nodeTableCells(t *testing.T, out, node string) map[string]string {
	t.Helper()
	lines := strings.Split(out, "\n")
	for i, line := range lines {
		if !strings.HasPrefix(strings.TrimSpace(line), "NODE ") {
			continue
		}
		headers := maintenanceColumnGap.Split(strings.TrimSpace(line), -1)
		for _, row := range lines[i+2:] {
			if strings.TrimSpace(row) == "" {
				break
			}
			cells := maintenanceColumnGap.Split(strings.TrimSpace(row), -1)
			if len(cells) == 0 || cells[0] != node {
				continue
			}
			if len(cells) != len(headers) {
				t.Fatalf("the row of %s has %d cells for %d columns: %q", node, len(cells), len(headers), row)
			}
			byHeader := map[string]string{}
			for j, header := range headers {
				byHeader[header] = cells[j]
			}
			return byHeader
		}
	}
	t.Fatalf("no table row for node %s\n--- output ---\n%s", node, out)
	return nil
}

// nodeDetailValue returns the value of one key line in the detail block
// of a node.
func nodeDetailValue(out, node, key string) (string, bool) {
	start := strings.Index(out, "  Node "+node+" (")
	if start < 0 {
		return "", false
	}
	block := out[start:]
	if end := strings.Index(block, "\n\n"); end >= 0 {
		block = block[:end]
	}
	for _, line := range strings.Split(block, "\n") {
		head, value, found := strings.Cut(line, ": ")
		if found && strings.TrimSpace(head) == key {
			return strings.TrimSpace(value), true
		}
	}
	return "", false
}

// T7. Criterion 5. Each node row shows the reboot band label, the
// stale-run flag, the lastRunState label, the applied value and the
// drift as the server sent them, on the row of that node. The detail
// block shows the desired value, its source, the pending reason and the
// last automatic run result.
func TestMaintenanceVerdictsShowNodeVerdictsAsSent(t *testing.T) {
	data := readMaintenanceFixture(t, "verdicts-full.json")
	out := renderMaintenanceData(t, data)
	envelope := decodeFixtureAny(t, data)
	alpha := envelope["clusters"].([]any)[0].(map[string]any)

	shown := func(obj map[string]any, key string) string {
		if label, ok := obj[key+labelSuffix].(string); ok && label != "" {
			return label
		}
		return maintenanceValue(obj[key])
	}
	for _, item := range alpha["nodes"].([]any) {
		node := item.(map[string]any)
		name := node["name"].(string)
		auto := node["autoUpdate"].(map[string]any)
		cells := nodeTableCells(t, out, name)
		for header, want := range map[string]string{
			"STATUS":           node["nodeMaintenanceStatusLabel"].(string),
			"REBOOT":           node["rebootPendingBandLabel"].(string),
			"LAST RUN":         node["lastRunStateLabel"].(string),
			"STALE RUN":        shown(node, "staleRun"),
			"AGENT STATE":      node["agentStateLabel"].(string),
			"AUTO INSTALL":     auto["appliedLabel"].(string),
			"DRIFT":            maintenanceValue(auto["drift"]),
			"SECURITY UPDATES": maintenanceValue(node["securityUpdateCount"]),
		} {
			if cells[header] != want {
				t.Errorf("node %s column %s: got %q, the server sent %q", name, header, cells[header], want)
			}
		}
		for key, want := range map[string]string{
			"desired":                 auto["desiredLabel"].(string),
			"source":                  auto["sourceLabel"].(string),
			"applied":                 auto["appliedLabel"].(string),
			"drift":                   maintenanceValue(auto["drift"]),
			"pendingReason":           shown(auto, "pendingReason"),
			"lastUnattendedRunResult": shown(auto, "lastUnattendedRunResult"),
		} {
			got, found := nodeDetailValue(out, name, key)
			if !found || got != want {
				t.Errorf("node %s detail %s: got %q (found %v), the server sent %q", name, key, got, found, want)
			}
		}
	}
	if !lineWithBoth(out, "alpha-node-two", "No package run for 30 days") {
		t.Errorf("the stale-run label must sit on the row of its node\n--- output ---\n%s", out)
	}
}

// T8. Criteria 2 and 4, amendment A9. A failure prints once: its
// sentence and its trace id. The machine reason and the attention tags
// do not print, and the plain detail sentence does not repeat it.
func TestMaintenanceVerdictsPrintAFailureOnce(t *testing.T) {
	out := renderMaintenanceFixture(t, "verdicts-full.json")
	for _, sentence := range []string{
		"No control plane node of this cluster is ready, so RunOS cannot read its Kubernetes version.",
		"RunOS could not read the node records of this cluster.",
	} {
		if n := strings.Count(out, sentence); n != 1 {
			t.Errorf("the failure sentence %q printed %d times, want once\n--- output ---\n%s", sentence, n, out)
		}
	}
	for _, trace := range []string{"trace-k8s-0001", "trace-nodes-0002"} {
		if !strings.Contains(out, trace) {
			t.Errorf("the trace id %q must print", trace)
		}
	}
	for _, hidden := range []string{"no_ready_control_plane", "node_records_unavailable",
		"kubernetes_patch_behind", "security_updates", "stale_run", "offline_or_blocked"} {
		if strings.Contains(out, hidden) {
			t.Errorf("the text view printed the machine word %q\n--- output ---\n%s", hidden, out)
		}
	}
	// A null failure prints no line.
	section, _ := clusterSection(out, "cluster-alpha")
	for _, line := range section {
		if strings.Contains(line, "failure") || strings.Contains(line, "Failure") {
			t.Errorf("a null failure must print no line: %q", line)
		}
	}
}

// T9. Criterion 6. The --json output carries the server response with
// every value unchanged, including the number text.
func TestMaintenanceVerdictsJSONOutputIsTheServerResponse(t *testing.T) {
	data := readMaintenanceFixture(t, "verdicts-full.json")
	out := captureStdout(t, func() {
		if err := NewFormatter(true).Format(data, maintenanceOutputDef()); err != nil {
			t.Fatalf("format json: %v", err)
		}
	})
	want := decodeFixtureAny(t, data)
	got, ok := decodeJSONObject([]byte(out))
	if !ok {
		t.Fatalf("the --json output is not a JSON object:\n%s", out)
	}
	if !reflect.DeepEqual(want, got) {
		t.Errorf("the --json output differs from the server response")
	}
	var compactWant, compactOut bytes.Buffer
	if err := json.Compact(&compactWant, data); err != nil {
		t.Fatalf("compact fixture: %v", err)
	}
	if err := json.Compact(&compactOut, []byte(out)); err != nil {
		t.Fatalf("compact output: %v", err)
	}
	if !strings.Contains(compactOut.String(), `"longestRebootPendingSeconds":4000000`) {
		t.Errorf("the --json output changed the number text of a count:\n%s", out)
	}
	if strings.Contains(out, "Summary") || strings.Contains(out, "not listed") {
		t.Errorf("the --json output carries text-view layout:\n%s", out)
	}
}

// T12. The new renderer files hold no K4 state value as a literal, no
// clock call and no version comparison. The two cluster states that
// select the one-line layout are the only exception, in one file.
func TestMaintenanceVerdictSourcesHoldNoWordList(t *testing.T) {
	stateValues := []string{
		"normal", "none", "pending", "due", "overdue", "ran", "never_ran", "not_reported", "unreadable",
		"on", "off", "set_outside_runos", "unknown", "awaiting_report", "node_offline", "agent_too_old",
		"apply_failed", "state_unknown", "node", "cluster", "succeeded", "failed", "masked", "runos_managed",
		"enabled_outside_runos", "up_to_date", "patch_available", "other_minor", "ahead", "live", "cache",
		"nodeward", "unavailable", "security_updates", "reboot_pending", "reboot_due", "reboot_overdue",
		"offline_or_blocked", "stale_run", "kubernetes_patch_behind", "no_ready_control_plane",
		"cluster_agent_offline", "node_records_unavailable", "timed_out", "internal",
	}
	layoutStates := []string{"offline", "no_nodes"}
	for _, file := range []string{"label_siblings.go", "maintenance_summary.go", "maintenance_verdicts.go"} {
		source, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("read %s: %v", file, err)
		}
		text := string(source)
		banned := stateValues
		if file != "maintenance_verdicts.go" {
			banned = append(append([]string{}, stateValues...), layoutStates...)
		}
		for _, word := range banned {
			if strings.Contains(text, `"`+word+`"`) {
				t.Errorf("%s carries the K4 state value %q as a literal; the server owns the words", file, word)
			}
		}
		for _, call := range []string{"semver", "CompareVersion", "compareVersion", "time.Since", "time.Now", "Sub("} {
			if strings.Contains(text, call) {
				t.Errorf("%s must hold no version comparison and no clock arithmetic; found %q", file, call)
			}
		}
	}
}
