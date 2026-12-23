package output

import (
	"strings"
	"testing"
)

// FCR 2081: a node with no stored name has a node id. "(not reported)" says that a fact is missing.
// The rule is the one of the Console and of the delete question: the name, else the node id.
func TestAnUnnamedNodeIsShownByItsNodeID(t *testing.T) {
	for layout, state := range map[string]string{"older": "", "verdicts": `"clusterState":"ok",`} {
		data := `{"generatedAt":"2026-01-01T00:00:00Z","clusters":[{` + state + `"cid":"abc","name":"one","nodes":[
			{"nid":"n1abc","name":" ","hostname":"host-one"},
			{"nid":"n2abc","name":"worker"},
			{"name":""}]}]}`
		out := captureStdout(t, func() {
			if err := NewFormatter(false).Format([]byte(data), nil); err != nil {
				t.Fatal(err)
			}
		})
		var cells []string
		for _, line := range strings.Split(out, "\n") {
			if fields := strings.Fields(line); len(fields) > 1 && strings.HasPrefix(line, "  ") && !strings.HasPrefix(line, "   ") {
				cells = append(cells, line)
			}
		}
		text := strings.Join(cells, "\n")
		for _, want := range []string{"\n  n1abc ", "\n  worker ", "\n  Node n1abc", "\n  Node worker (n2abc)", "\n  Node (not reported) ((not reported))"} {
			if !strings.Contains("\n"+text+"\n", want) {
				t.Errorf("%s layout: no line %q in:\n%s", layout, want, out)
			}
		}
		if strings.Contains(out, "Node (not reported) (n1abc)") || strings.Contains(out, "n1abc (n1abc)") || !strings.Contains(out, "host-one") {
			t.Errorf("%s layout:\n%s", layout, out)
		}
	}
}
