package output

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/backupfixture"
	"github.com/runos-official/cli/internal/manifest"
)

const (
	mirrorNotice = "MinIO service backups are a live mirror, and this list does not show or delete them."
	setReason    = "A PostgreSQL or MySQL backup file can only be deleted together with all backup files of its deleted service."
)

// longKey is longer than the 40 characters at which the generic table cuts a cell.
var longKey = "runos-backups/postgresql-ab123/postgresql-ab123/wals/" + strings.Repeat("0", 160) + ".gz"

func listOutput(t *testing.T, command string) *manifest.Output {
	t.Helper()
	for _, c := range backupfixture.Manifest().Commands {
		if c.Command == command {
			return c.Output
		}
	}
	t.Fatalf("no command %s in the fixture", command)
	return nil
}

func renderList(t *testing.T, command, body string, jsonOutput bool) string {
	t.Helper()
	return captureStdout(t, func() {
		if err := NewFormatter(jsonOutput).Format([]byte(body), listOutput(t, command)); err != nil {
			t.Fatalf("format: %v", err)
		}
	})
}

func hasLine(output, line string) bool {
	for _, got := range strings.Split(output, "\n") {
		if got == line {
			return true
		}
	}
	return false
}

func assertContains(t *testing.T, output string, wanted ...string) {
	t.Helper()
	for _, w := range wanted {
		if !strings.Contains(output, w) {
			t.Errorf("output lacks %q:\n%s", w, output)
		}
	}
}

func fileListBody() string {
	return `{"files":[{"key":"` + longKey + `","ownerKind":"service","ownerId":"postgresql-ab123","ownerName":"orders",
		"ownerState":"deleted","kind":"postgresql","time":"2026-01-01T00:00:00Z","sizeBytes":1572864,"deletable":false,
		"reasonCode":"single_file_not_deletable","reason":"` + setReason + `","futureField":"kept"},
		{"key":"runos-backups/stray-object-with-a-name-that-no-shape-knows","ownerState":"unknown",
		"time":"2026-01-02T00:00:00Z","sizeBytes":12,"deletable":false,"reasonCode":"key_not_recognised",
		"reason":"The object does not have the name of a RunOS backup file, so RunOS does not delete it."}],
		"nextCursor":"c1","notices":["` + mirrorNotice + `"],"pageNote":"additive"}`
}

func TestBackupFileList_PrintsEveryKeyAndReasonInFull(t *testing.T) {
	out := renderList(t, "integrations/backup-files", fileListBody(), false)

	// A copy of the key line takes the key and nothing else.
	if !hasLine(out, longKey) {
		t.Errorf("the long key must stand alone on its line:\n%s", out)
	}
	if !hasLine(out, "runos-backups/stray-object-with-a-name-that-no-shape-knows") {
		t.Errorf("a file without owner fields must list its key:\n%s", out)
	}
	assertContains(t, out, setReason, "single_file_not_deletable", "key_not_recognised",
		"service postgresql-ab123", "orders", "owner state: deleted", "kind:        postgresql",
		"2026-01-01T00:00:00Z", "1.5 MiB (1572864 bytes)", "12 bytes", "deletable:   no",
		"futureField", "kept", "pageNote", "additive", mirrorNotice)
	if strings.Contains(out, "...") {
		t.Errorf("no value may be cut:\n%s", out)
	}
}

func TestBackupOwnerList_PrintsTheOwnerAndTheFullReason(t *testing.T) {
	body := `{"owners":[{"ownerKind":"cluster","ownerId":"abc123","ownerName":"demo","ownerState":"exists","kind":"etcd","deletable":true},
		{"ownerKind":"service","ownerId":"mysql-cd456","ownerState":"unknown","kind":"mysql","deletable":false,
		"reasonCode":"owner_state_unknown","reason":"RunOS cannot tell whether the service still exists, so it does not delete the backup files of the service."}],
		"notices":["` + mirrorNotice + `"]}`
	out := renderList(t, "integrations/backup-owners", body, false)
	assertContains(t, out, "cluster abc123", "demo", "owner state: exists", "kind:        etcd", "deletable:   yes",
		"service mysql-cd456", "owner state: unknown",
		"RunOS cannot tell whether the service still exists, so it does not delete the backup files of the service.",
		"owner_state_unknown", mirrorNotice)
}

func TestBackupList_AnEmptyPage(t *testing.T) {
	tests := []struct {
		name, command, body string
		wantSaid, notSaid   []string
	}{
		{
			name: "files with a next page", command: "integrations/backup-files",
			body:     `{"files":[],"nextCursor":"c2","notices":["` + mirrorNotice + `"]}`,
			wantSaid: []string{"This page holds no backup files. More pages exist.", mirrorNotice},
			notSaid:  []string{"No items found", "No backup files exist", "0 entries"},
		},
		{
			name: "owners with a next page", command: "integrations/backup-owners",
			body:     `{"owners":[],"nextCursor":"c2","notices":["` + mirrorNotice + `"]}`,
			wantSaid: []string{"This page holds no backup owners. More pages exist.", mirrorNotice},
			notSaid:  []string{"No items found", "No backup owners exist", "0 entries"},
		},
		{
			name: "the last page of files", command: "integrations/backup-files",
			body:     `{"files":[],"notices":["` + mirrorNotice + `"]}`,
			wantSaid: []string{"No backup files exist", mirrorNotice},
			notSaid:  []string{"More pages exist"},
		},
		{
			name: "a next page without notices", command: "integrations/backup-files",
			body:     `{"files":[],"nextCursor":"c2"}`,
			wantSaid: []string{"More pages exist"},
			notSaid:  []string{"No items found", "No backup files exist", "0 entries"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out := renderList(t, tt.command, tt.body, false)
			assertContains(t, out, tt.wantSaid...)
			for _, no := range tt.notSaid {
				if strings.Contains(out, no) {
					t.Errorf("output must not say %q:\n%s", no, out)
				}
			}
		})
	}
}

func TestBackupList_JSONIsTheUnchangedBody(t *testing.T) {
	out := renderList(t, "integrations/backup-files", fileListBody(), true)
	var got, want any
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("not one JSON document: %v\n%s", err, out)
	}
	if err := json.Unmarshal([]byte(fileListBody()), &want); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("--json changed the body:\n%s", out)
	}
}

// An object name under a managed root can hold any byte. A control character must not reach
// the terminal as itself.
func TestBackupList_EscapesControlCharacters(t *testing.T) {
	body := `{"files":[{"key":"runos-backups/a\u001b[2Jb\nc","deletable":false,"reason":"x\u0007y"}]}`
	out := renderList(t, "integrations/backup-files", body, false)
	if strings.ContainsAny(out, "\x1b\x07") || hasLine(out, "c") {
		t.Errorf("control characters reached the output: %q", out)
	}
	assertContains(t, out, `"runos-backups/a\x1b[2Jb\nc"`)
}

// The hook takes backup lists only.
func TestBackupListHook_LeavesOtherListsAlone(t *testing.T) {
	definition := &manifest.Output{Type: "array", Fields: []manifest.OutputField{{Name: "path"}}}
	for _, body := range []string{
		`{"files":[{"path":"a.txt","deletable":true}]}`,
		`{"owners":[{"ownerId":"abc123"}]}`,
		`{"files":[]}`,
	} {
		out := captureStdout(t, func() {
			if err := NewFormatter(false).Format([]byte(body), definition); err != nil {
				t.Fatal(err)
			}
		})
		if strings.Contains(out, "backup") {
			t.Errorf("%s was rendered as a backup list:\n%s", body, out)
		}
	}
}
