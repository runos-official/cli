package output

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// filterEnvelope returns the verdicts fixture as the response to a read
// that echoes the given filter object.
func filterEnvelope(t *testing.T, filter any) map[string]any {
	t.Helper()
	envelope := decodeFixtureAny(t, readMaintenanceFixture(t, "verdicts-full.json"))
	envelope["filter"] = filter
	return envelope
}

// filterLine returns the printed line that carries the key, or "" when
// no line does.
func filterLine(out, key string) string {
	for _, line := range strings.Split(out, "\n") {
		if head, _, found := strings.Cut(line, ": "); found && strings.TrimSpace(head) == key {
			return line
		}
	}
	return ""
}

// Story 591, criteria 2 and 5. A tag with no label sibling prints as
// words, for the three tags of the panel and one cluster tag, and the
// raw tag never reaches the text view.
func TestMaintenanceVerdictsFilterTagPrintsAsWords(t *testing.T) {
	cases := []struct{ tag, words string }{
		{"reboot_overdue", "reboot overdue"},
		{"offline_or_blocked", "offline or blocked"},
		{"reboot_pending", "reboot pending"},
		{"security_updates", "security updates"},
		{"kubernetes_patch_behind", "kubernetes patch behind"},
	}
	for _, tc := range cases {
		t.Run(tc.tag, func(t *testing.T) {
			out := renderMaintenanceData(t, encodeFixture(t, filterEnvelope(t, map[string]any{"cid": nil, "attention": tc.tag})))
			if got := strings.TrimSpace(filterLine(out, "attention")); got != "attention: "+tc.words {
				t.Errorf("filter line = %q, want %q\n--- output ---\n%s", got, "attention: "+tc.words, out)
			}
			if strings.Contains(out, tc.tag) {
				t.Errorf("the raw tag %q reached the text view\n--- output ---\n%s", tc.tag, out)
			}
		})
	}
}

// Story 591, criteria 3 and 4. A non-empty attentionLabel prints in
// place of the tag. A null, empty or blank label falls back to the tag
// with spaces and never prints an empty value.
func TestMaintenanceVerdictsFilterLabelWinsAndEmptyLabelFallsBack(t *testing.T) {
	cases := []struct {
		name  string
		label any
		want  string
	}{
		{"label", "Reboot is overdue", "Reboot is overdue"},
		{"label with underscore stays as sent", "Reboot_overdue now", "Reboot_overdue now"},
		{"null label", nil, "reboot overdue"},
		{"empty label", "", "reboot overdue"},
		{"blank label", "  ", "reboot overdue"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			filter := map[string]any{"cid": nil, "attention": "reboot_overdue", "attentionLabel": tc.label}
			out := renderMaintenanceData(t, encodeFixture(t, filterEnvelope(t, filter)))
			if got := strings.TrimSpace(filterLine(out, "attention")); got != "attention: "+tc.want {
				t.Errorf("filter line = %q, want %q\n--- output ---\n%s", got, "attention: "+tc.want, out)
			}
			if filterLine(out, "attentionLabel") != "" {
				t.Errorf("the label sibling printed as its own line\n--- output ---\n%s", out)
			}
			if strings.Contains(out, "reboot_overdue") {
				t.Errorf("the raw tag reached the text view\n--- output ---\n%s", out)
			}
		})
	}
}

// Story 591, criterion 6. An absent filter prints no filter block, and a
// cid filter prints as before.
func TestMaintenanceVerdictsFilterAbsentAndCidOnly(t *testing.T) {
	out := renderMaintenanceData(t, encodeFixture(t, filterEnvelope(t, map[string]any{"cid": nil, "attention": nil})))
	if filterLine(out, "attention") != "" || filterLine(out, "cid") != "" {
		t.Errorf("an absent filter must print no filter line\n--- output ---\n%s", out)
	}

	out = renderMaintenanceData(t, encodeFixture(t, filterEnvelope(t, map[string]any{"cid": "cl-test-1", "attention": nil})))
	if got := strings.TrimSpace(filterLine(out, "cid")); !strings.HasSuffix(got, ": cl-test-1") {
		t.Errorf("a cid filter must print its cid unchanged; line %q\n--- output ---\n%s", got, out)
	}
	if filterLine(out, "attention") != "" {
		t.Errorf("a cid-only filter must print no attention line\n--- output ---\n%s", out)
	}
}

// Story 591, criterion 7. The tag still selects the layout: the same
// tag keeps an offline cluster in full, and it does not change under
// the words rule.
func TestMaintenanceVerdictsFilterWordsKeepLayoutKeyedOnTheTag(t *testing.T) {
	out := renderMaintenanceData(t, encodeFixture(t, filterEnvelope(t, map[string]any{"cid": nil, "attention": "offline_or_blocked"})))
	section, _ := clusterSection(out, "cluster-offline")
	if section == nil || strings.Contains(strings.Join(section, "\n"), "not listed") {
		t.Errorf("a filtered read must print the offline cluster in full\n--- output ---\n%s", out)
	}
}

// Story 591, criterion 8. The words rule is a text-view rule. The --json
// output of a filtered response equals the server response, with the tag
// as sent.
func TestMaintenanceVerdictsFilteredJSONOutputIsTheServerResponse(t *testing.T) {
	data := encodeFixture(t, filterEnvelope(t, map[string]any{"cid": nil, "attention": "reboot_overdue"}))
	out := captureStdout(t, func() {
		if err := NewFormatter(true).Format(data, maintenanceOutputDef()); err != nil {
			t.Fatalf("format json: %v", err)
		}
	})
	got, ok := decodeJSONObject([]byte(out))
	if !ok {
		t.Fatalf("the --json output is not a JSON object:\n%s", out)
	}
	if !reflect.DeepEqual(decodeFixtureAny(t, data), got) {
		t.Errorf("the --json output differs from the server response\n%s", out)
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, []byte(out)); err != nil {
		t.Fatalf("compact output: %v", err)
	}
	if !strings.Contains(compact.String(), `"attention":"reboot_overdue"`) {
		t.Errorf("the --json output must keep the tag as sent:\n%s", out)
	}
}

// The words rule must not change the decoded response it reads.
func TestMaintenanceVerdictsFilterWordsDoNotMutateTheResponse(t *testing.T) {
	filter := map[string]any{"cid": nil, "attention": "reboot_overdue"}
	envelope := filterEnvelope(t, filter)
	clusters, _ := maintenanceClusters(envelope)
	captureStdout(t, func() { printMaintenanceVerdicts(envelope, clusters) })
	if filter["attention"] != "reboot_overdue" {
		t.Errorf("the render changed the response filter to %v", filter["attention"])
	}
}
