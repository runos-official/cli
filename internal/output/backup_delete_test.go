package output

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/backupfixture"
)

func decodeAs[T any](t *testing.T, body string) T {
	t.Helper()
	var value T
	if err := json.Unmarshal([]byte(body), &value); err != nil {
		t.Fatalf("decode %s: %v", body, err)
	}
	return value
}

func TestRenderBackupDeletion(t *testing.T) {
	deletion := decodeAs[BackupDeletion](t, `{"deletionId":"del-1","integrationId":"intg1","trigger":"cluster_delete",
		"owner":{"ownerKind":"cluster","ownerId":"abc123","ownerName":"demo"},"state":"finished","complete":false,
		"deleted":1,"refused":1,"failed":1,"skipped":4,"reasonCode":"interrupted","reason":"`+backupfixture.InterruptedReason+`",
		"results":[{"key":"`+backupfixture.KeyOne+`","outcome":"deleted"},
		{"key":"`+backupfixture.KeyTwo+`","outcome":"refused","reasonCode":"store_access_denied","reason":"`+backupfixture.DeniedReason+`"},
		{"key":"`+backupfixture.KeyThree+`","outcome":"held_by_a_later_rule","reasonCode":"a_later_code"}]}`)
	var out strings.Builder
	RenderBackupDeletion(&out, deletion)
	RenderBackupResults(&out, deletion.Results)

	assertContains(t, out.String(), "del-1", "intg1", "cluster abc123 (demo)", "cluster_delete", "state:       finished",
		"complete:    no", "deleted:     1", "refused:     1", "failed:      1", "skipped:     4",
		backupfixture.InterruptedReason+" [interrupted]",
		backupfixture.KeyOne, backupfixture.KeyTwo, backupfixture.KeyThree,
		backupfixture.DeniedReason+" [store_access_denied]",
		// An outcome and a code that this CLI does not know print as given.
		"held_by_a_later_rule", "a_later_code")
	for _, key := range []string{backupfixture.KeyOne, backupfixture.KeyTwo, backupfixture.KeyThree} {
		if !hasLine(out.String(), key) {
			t.Errorf("key %s must stand alone on its line:\n%s", key, out.String())
		}
	}
}

// The locator of a job result is what remains when the deletion read gives nothing.
func TestRenderBackupLocator(t *testing.T) {
	tests := []struct {
		name, body      string
		wanted, missing []string
	}{
		{
			name:    "from the creation of the job",
			body:    `{"deletionId":"del-1","integrationId":"intg1"}`,
			wanted:  []string{"del-1", "intg1"},
			missing: []string{"deleted:", "complete:"},
		},
		{
			name:   "after the finish",
			body:   `{"deletionId":"del-1","integrationId":"intg1","complete":false,"deleted":2,"refused":3,"failed":0,"skipped":1,"reasonCode":"interrupted"}`,
			wanted: []string{"complete:    no", "deleted:     2", "refused:     3", "failed:      0", "skipped:     1", "interrupted"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out strings.Builder
			RenderBackupLocator(&out, decodeAs[BackupDeletion](t, tt.body))
			assertContains(t, out.String(), tt.wanted...)
			for _, no := range tt.missing {
				if strings.Contains(out.String(), no) {
					t.Errorf("output must not hold %q:\n%s", no, out.String())
				}
			}
		})
	}
}

func TestRenderBackupOwners(t *testing.T) {
	entries := []BackupOwnerLine{
		{Owner: BackupOwner{IntegrationID: "intg1", OwnerKind: "cluster", OwnerID: "abc123", Kind: "etcd"}, Command: "run-one"},
		{Owner: BackupOwner{IntegrationID: "intg1", OwnerKind: "service", OwnerID: "postgresql-ab123", Kind: "postgresql"}, Command: "run-two"},
	}
	var out strings.Builder
	RenderBackupOwners(&out, entries)
	assertContains(t, out.String(), "intg1", "cluster abc123 (etcd)", "run-one", "service postgresql-ab123 (postgresql)", "run-two")

	out.Reset()
	RenderBackupOwners(&out, nil)
	assertContains(t, out.String(), "RunOS found no backup file.")

	out.Reset()
	RenderNotManaged(&out, []string{"media-store", "scratch"})
	if !hasLine(out.String(), "  media-store") || !hasLine(out.String(), "  scratch") {
		t.Errorf("each name needs its own line:\n%s", out.String())
	}

	out.Reset()
	RenderNotManaged(&out, nil)
	if out.Len() != 0 {
		t.Errorf("no name, no text: %q", out.String())
	}
}

func TestRenderAcceptedBackupDelete(t *testing.T) {
	var out strings.Builder
	RenderAcceptedBackupDelete(&out, "del-1", "job-1", "follow-it", "read-it")
	assertContains(t, out.String(), "del-1", "job-1", "follow-it", "read-it")
}

// The report prints the command that reads a deletion. The answer of that command must not
// cut a key or a reason either.
func TestFormatBackupDeletionRead(t *testing.T) {
	body := `{"deletionId":"del-1","integrationId":"intg1","trigger":"owner","owner":{"ownerKind":"cluster","ownerId":"abc123"},
		"state":"finished","complete":false,"deleted":0,"refused":1,"failed":0,"skipped":0,
		"results":[{"key":"` + longKey + `","outcome":"refused","reasonCode":"store_access_denied","reason":"` + backupfixture.DeniedReason + `"}],
		"nextCursor":"c1","laterField":"kept"}`
	out := renderList(t, "integrations/backup-deletions/show", body, false)
	if !hasLine(out, longKey) {
		t.Errorf("the key must stand alone on its line:\n%s", out)
	}
	assertContains(t, out, backupfixture.DeniedReason+" [store_access_denied]", "complete:    no", "refused:     1",
		"laterField", "kept", "More pages exist.")

	var got map[string]any
	if err := json.Unmarshal([]byte(renderList(t, "integrations/backup-deletions/show", body, true)), &got); err != nil || got["deletionId"] != "del-1" {
		t.Errorf("--json changed the body: %v %v", got, err)
	}
}
