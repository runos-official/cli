package mcp

import (
	"strings"
	"testing"
)

// Finding 2505: Conductor puts no rule on parentheses in a cluster name, so the display form
// "<id> (<cluster name>)" of every such name still addresses <id>.

func TestDisplayFormOfEveryClusterNameAddressesItsID(t *testing.T) {
	names := map[string]string{
		"an unclosed parenthesis":     "Staging (east",
		"an unopened parenthesis":     "Region) East",
		"a leading parenthesis":       "(east",
		"a trailing parenthesis":      "East)",
		"a numbered name":             "1) Prod (old)",
		"two groups in one name":      "Prod (eu) backup (old)",
		"a name that starts a group":  "(eu) prod",
		"only a closing parenthesis":  ")",
		"only an opening parenthesis": "(",
		// The second group never closes, so this text is no two display forms.
		"a name like an unfinished second form": "one) def456 (two (east",
	}
	for label, name := range names {
		display := namedCluster + " (" + name + ")"
		t.Run(label+"/read", func(t *testing.T) {
			f := newClusterArgFixture(t, savedCluster)
			result := callTool(t, f.server(clusterArgManifest(), "read", savedCluster), "apps_show",
				map[string]any{"id": "x1", "cid": display})
			if result.IsError {
				t.Fatalf("cid %q was refused: %s", display, result.Content[0].Text)
			}
			if got, want := strings.Join(f.sent(), "\n"), "GET /acct1/abc123/apps/x1 "; got != want {
				t.Errorf("requests = %q, want %q", got, want)
			}
		})
		t.Run(label+"/delete", func(t *testing.T) {
			f := newClusterArgFixture(t, savedCluster)
			result := callTool(t, f.server(clusterArgManifest(), "write", savedCluster), "clusters_delete",
				map[string]any{"cid": display, "confirm": true})
			if result.IsError {
				t.Fatalf("cid %q was refused: %s", display, result.Content[0].Text)
			}
			if got, want := strings.Join(f.sent(), "\n"), "DELETE /acct1/clusters/abc123?deleteBackups=false "; got != want {
				t.Errorf("requests = %q, want %q", got, want)
			}
		})
		t.Run(label+"/subprocess", func(t *testing.T) {
			f := newClusterArgFixture(t, savedCluster)
			result := callTool(t, f.server(clusterArgManifest(), "read", savedCluster), "apps_pull",
				map[string]any{"cid": display})
			if result.IsError {
				t.Fatalf("cid %q was refused: %s", display, result.Content[0].Text)
			}
			if got, want := strings.Join(f.starts(t), "\n"), "apps pull --json --cid abc123"; got != want {
				t.Errorf("subprocess = %q, want %q", got, want)
			}
		})
	}
}

// Text that names a second cluster, or that does not end with the name, stays refused. A
// cluster name of the very shape "one) def456 (two" reads as the first row, so its caller
// passes the bare id.
func TestTextThatIsNoSingleDisplayFormStaysRefused(t *testing.T) {
	texts := map[string]string{
		"two display forms":                 "abc123 (one) def456 (two)",
		"three display forms":               "abc123 (one) def456 (two) ghi789 (three)",
		"two forms with groups in names":    "abc123 (Lab (old)) def456 (Prod (eu))",
		"a second form with an empty name":  "abc123 (one) def456 ()",
		"a first form with an empty name":   "abc123 () def456 (two)",
		"an id and free text":               "abc123 and the other one",
		"a form and free text":              "abc123 (one) and the other one",
		"free text before the parenthesis":  "abc123 prod (one)",
		"a form and a second id":            "abc123 (one) def456",
		"a form and a trailing blank":       "abc123 (one) ",
		"two blanks before the parenthesis": "abc123  (one)",
	}
	for label, text := range texts {
		t.Run(label, func(t *testing.T) {
			f := newClusterArgFixture(t, savedCluster)
			result := callTool(t, f.server(clusterArgManifest(), "write", savedCluster), "clusters_delete",
				map[string]any{"cid": text, "confirm": true})
			assertClusterRefusal(t, f, result)
		})
	}
}
