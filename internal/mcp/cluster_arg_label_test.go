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
		// A comma is a legal character of a name, so this is one name too.
		"a name like two forms and a comma": "one), def456 (two",
		// Spaces that are no control character and part no line.
		"a name with a no-break space": "Lab\u00a0east",
		// The server keeps the joiner inside an emoji sequence.
		"a name with a joined emoji": "Lab \U0001F469\u200d\U0001F4BB",
		// The server also keeps the non-joiner between Persian letters, and the tags of a flag.
		"a name with a non-joiner":     "\u0645\u06cc\u200c\u0634",
		"a name with a flag of a part": "Lab \U0001F3F4\U000E0067\U000E0062\U000E007F",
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

// Text that names a second cluster, that does not end with the name, or that holds a
// character that no cluster name can hold stays refused (findings 2505 and 2509). A cluster
// name of the very shape "one) def456 (two" reads as the first row, so its caller passes the
// bare id.
func TestTextThatIsNoSingleDisplayFormStaysRefused(t *testing.T) {
	texts := map[string]string{
		"two display forms":                 "abc123 (one) def456 (two)",
		"three display forms":               "abc123 (one) def456 (two) ghi789 (three)",
		"two forms with groups in names":    "abc123 (Lab (old)) def456 (Prod (eu))",
		"a name that reads as two forms":    "abc123 (West) Lab (East)",
		"a second form with an empty name":  "abc123 (one) def456 ()",
		"a first form with an empty name":   "abc123 () def456 (two)",
		"an id and free text":               "abc123 and the other one",
		"a form and free text":              "abc123 (one) and the other one",
		"free text before the parenthesis":  "abc123 prod (one)",
		"a form and a second id":            "abc123 (one) def456",
		"a form and a trailing blank":       "abc123 (one) ",
		"two blanks before the parenthesis": "abc123  (one)",
		// The server refuses these characters in a name (Conductor validateName.ts).
		"forms parted by a line break":          "abc123 (one)\ndef456 (two)",
		"forms parted by a carriage return":     "abc123 (one)\r\ndef456 (two)",
		"forms parted by a tab":                 "abc123 (one)\tdef456 (two)",
		"forms parted by a next line control":   "abc123 (one)\u0085def456 (two)",
		"forms parted by a line separator":      "abc123 (one)\u2028def456 (two)",
		"forms parted by a paragraph separator": "abc123 (one)\u2029def456 (two)",
		"a line break in the name":              "abc123 (one\ntwo)",
		"a NUL in the name":                     "abc123 (on\x00e)",
		"a delete character in the name":        "abc123 (on\x7fe)",
		// Invisible characters, which the server refuses too (invisibleCharacters.ts).
		"forms parted by a zero width space": "abc123 (one)\u200b def456 (two)",
		// A joiner or a tag passes in a name, but it must not hide a second form.
		"forms with a joiner between them":      "abc123 (one)\u200d def456 (two)",
		"forms with a non-joiner between them":  "abc123 (one) \u200cdef456 (two)",
		"forms with a tag before the second id": "abc123 (one) \U000E007Fdef456 (two)",
		"a right to left override in a name":    "abc123 (on\u202ee)",
		"a byte order mark in a name":           "abc123 (\ufeffone)",
	}
	calls := map[string]struct {
		category, tool string
		args           map[string]any
	}{
		"read":             {"read", "apps_show", map[string]any{"id": "x1"}},
		"confirmed delete": {"write", "clusters_delete", map[string]any{"confirm": true, "deleteBackups": true}},
		"subprocess":       {"read", "apps_pull", map[string]any{}},
	}
	for label, text := range texts {
		for kind, call := range calls {
			t.Run(label+"/"+kind, func(t *testing.T) {
				f := newClusterArgFixture(t, savedCluster)
				args := cloneArgs(call.args)
				args["cid"] = text
				assertClusterRefusal(t, f, callTool(t, f.server(clusterArgManifest(), call.category, savedCluster), call.tool, args))
			})
		}
	}
}
