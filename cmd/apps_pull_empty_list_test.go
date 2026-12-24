package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/apps"
)

// FCR 4073: secretFiles: [] is no difference while the server has no secret
// file, and a pull would still write a file without that line.
func TestAppsPullKeepsAnEmptyListUntilForce(t *testing.T) {
	w := domainDriftWorld(t, nil)
	srv := w.serve()
	dir := t.TempDir()
	var entry *driftedAppEntry // of the last pull, as --json shows it
	pull := func(force bool) (refused bool, out string) {
		out = captureStdout(t, func() {
			captureStderr(t, func() {
				var err error
				_, _, entry, err = pullOne(apps.NewService(srv.URL, "tok", "k1", "acc1"), dir, "k1", "acc1",
					apps.AppSummary{ID: worldAppID, Name: "demo"}, force, false, false, "", false, false, true, false, "")
				if err != nil {
					t.Fatal(err)
				}
			})
		})
		return entry != nil, out
	}
	if refused, out := pull(false); refused {
		t.Fatalf("the first pull is refused\n%s", out)
	}
	files, err := filepath.Glob(filepath.Join(dir, "runos*.yaml"))
	if err != nil || len(files) != 1 {
		t.Fatalf("yaml files = %v (%v), want one", files, err)
	}
	read := func() string {
		b, err := os.ReadFile(files[0])
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	pulled := read()
	if err := os.WriteFile(files[0], []byte(pulled+"secretFiles: []\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	refused, out := pull(false)
	if !refused || !strings.Contains(out, "secretFiles: []  is only in your file") || read() != pulled+"secretFiles: []\n" {
		t.Errorf("refused = %v; want a refusal that names the line and leaves the file\n%s\n%s", refused, out, read())
	}
	if got, err := json.Marshal(entry); err != nil || string(got) != `{"id":"`+worldAppID+`","name":"demo","removeAllLists":["secretFiles"]}` {
		t.Errorf("--json does not name the line: %s (%v)", got, err)
	}
	if refused, out = pull(true); refused || read() != pulled {
		t.Errorf("refused = %v with --force; want the pulled file\n%s\n%s", refused, out, read())
	}

	// The same when the server has an entry that the line would remove.
	w.app["nodeAffinityTags"] = []any{"gpu"}
	if err := os.WriteFile(files[0], []byte(pulled+"nodeAffinityTags: []\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	refused, out = pull(false)
	if !refused || !strings.Contains(out, "nodeAffinityTags: []  is only in your file") || read() != pulled+"nodeAffinityTags: []\n" {
		t.Errorf("refused = %v; want a refusal that names the line and leaves the file\n%s\n%s", refused, out, read())
	}
	if refused, out = pull(true); refused || !strings.Contains(read(), "nodeAffinityTags:\n    - gpu\n") {
		t.Errorf("refused = %v with --force; want the tag of the server\n%s\n%s", refused, out, read())
	}
}
