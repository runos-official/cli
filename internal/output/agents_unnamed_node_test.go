package output

import (
	"strings"
	"testing"
)

// FCR 3921: a node with no stored name could not be told apart from another one in the list.
func TestAgentsListShowsAnUnnamedNodeByItsNodeID(t *testing.T) {
	data := `{"targetVersions":{"nodeAgent":"1.0.0","clusterAgent":"1.0.0"},"clusters":[{"cid":"abc","name":"one","status":"ok",
		"clusterAgent":{},"nodes":[
			{"nid":"n1abc","name":"","hostname":"host-one","agentStateDetail":"first"},
			{"nid":"n2abc","agentStateDetail":"second"},
			{"nid":"n3abc","name":"worker","agentStateDetail":"third"}]}]}`
	out := captureStdout(t, func() {
		if err := NewFormatter(false).Format([]byte(data), agentsOutputDef()); err != nil {
			t.Fatal(err)
		}
	})
	for _, want := range []string{"\n  n1abc ", "\n  n2abc ", "\n  worker ", "n1abc agent detail: first", "n2abc agent detail: second", "worker agent detail: third"} {
		if !strings.Contains(out, want) {
			t.Errorf("the list lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "n3abc") {
		t.Errorf("a named node shows its id too:\n%s", out)
	}
}
