package dynacmd

import (
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/manifest"
)

const (
	backupsStay    = "The backup files stay. Pass --delete-backups to delete them too."
	backupsDeleted = "RunOS also deletes the backup files. Nobody can restore them."
)

func TestBackupSentence(t *testing.T) {
	cases := []struct {
		name  string
		cmd   manifest.Command
		input map[string]any
		want  string
	}{
		{name: "false", cmd: clustersDelete, input: map[string]any{"deleteBackups": false}, want: backupsStay},
		{name: "absent", cmd: clustersDelete, input: map[string]any{}, want: backupsStay},
		{name: "true", cmd: clustersDelete, input: map[string]any{"deleteBackups": true}, want: backupsDeleted},
		{name: "true, flag shape", cmd: clustersDeleteFlagShape, input: map[string]any{"deleteBackups": true}, want: backupsDeleted},
		{name: "false, flag shape", cmd: clustersDeleteFlagShape, input: map[string]any{"deleteBackups": false}, want: backupsStay},
		{name: "a service delete", cmd: postgresqlDelete, input: map[string]any{"deleteBackups": true}, want: backupsDeleted},
		{name: "a value that is not a boolean", cmd: clustersDelete, input: map[string]any{"deleteBackups": "yes"}, want: backupsDeleted},
		{name: "a null", cmd: clustersDelete, input: map[string]any{"deleteBackups": nil}, want: backupsDeleted},
		{name: "a command without the input", cmd: backupFilesDelete, input: map[string]any{"key": "k"}, want: ""},
		{name: "a command with no input at all", cmd: manifest.Command{}, input: nil, want: ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := backupSentence(tc.cmd, tc.input, false); got != tc.want {
				t.Errorf("backupSentence = %q, want %q", got, tc.want)
			}
		})
	}
}

// Criterion 2: without --yes on a non-terminal stdin the command refuses, sends nothing,
// and says what the call would delete.
func TestConfirmDestructive_RefusalNamesTheBackupChoice(t *testing.T) {
	cases := []struct {
		name string
		cmd  manifest.Command
		argv []string
		file string
		want []string
	}{
		{name: "the flag", cmd: clustersDelete, argv: []string{"abc", "--delete-backups"}, want: []string{"cid=abc", "delete-backups=true", backupsDeleted}},
		{name: "the flag, flag shape", cmd: clustersDeleteFlagShape, argv: []string{"abc", "--delete-backups"}, want: []string{"cid=abc", "delete-backups=true", backupsDeleted}},
		{name: "the file", cmd: clustersDelete, argv: []string{"abc"}, file: "deleteBackups: true\n", want: []string{"cid=abc", "delete-backups=true", backupsDeleted}},
		{name: "the file carries the cid too", cmd: clustersDeleteFlagShape, file: "cid: other\ndeleteBackups: true\n", want: []string{"cid=other", "delete-backups=true", backupsDeleted}},
		{name: "without the option", cmd: clustersDelete, argv: []string{"abc"}, want: []string{"(target: cid=abc)", backupsStay}},
		{name: "a service delete on the default cluster", cmd: postgresqlDelete, argv: []string{"svc1"}, want: []string{"id=svc1", "cid=" + warnTestClusterID + " (the default cluster)", backupsStay}},
		{name: "a backup delete by owner", cmd: backupFilesDelete, argv: []string{"intg1", "--owner-kind", "cluster", "--owner-id", "abc"}, want: []string{"(target: integrationId=intg1 owner-kind=cluster owner-id=abc)"}},
		{name: "a backup delete by key", cmd: backupFilesDelete, argv: []string{"intg1", "--key", longBackupKey}, want: []string{"(target: integrationId=intg1 key=" + longBackupKey + ")"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			argv := append([]string{}, tc.argv...)
			if tc.file != "" {
				argv = append(argv, "-f", bodyFile(t, tc.file))
			}
			calls, err := runLeaf(t, tc.cmd, argv...)
			if err == nil {
				t.Fatal("a run with no terminal and no --yes must exit non-zero")
			}
			if len(calls) != 0 {
				t.Errorf("requests = %q, want none", calls)
			}
			for _, want := range append(tc.want, "--yes") {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("refusal %q misses %q", err, want)
				}
			}
			if tc.cmd.Command == backupFilesDelete.Command && strings.Contains(err.Error(), "backup files") {
				t.Errorf("refusal %q speaks about backups, but the command has no deleteBackups input", err)
			}
		})
	}
}

// --yes keeps its meaning: the call goes out with what the caller chose.
func TestConfirmDestructive_YesSendsTheCall(t *testing.T) {
	calls, err := runLeaf(t, clustersDelete, "abc", "--delete-backups", "--yes")
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	want := "DELETE /" + warnTestAccountID + "/clusters/abc?deleteBackups=true "
	if len(calls) != 1 || calls[0] != want {
		t.Errorf("requests = %q, want [%q]", calls, want)
	}
}

// The terminal wording. The backup sentence has its own line, before the question.
func TestConfirmationTexts(t *testing.T) {
	withBackups := destructiveCall{target: "cid=abc delete-backups=true", backups: backupsDeleted}
	prompt := confirmationPrompt("clusters delete", withBackups)
	want := "About to run `clusters delete` against cid=abc delete-backups=true\n" +
		"This is irreversible (the conductor may not be able to restore deleted state).\n" +
		backupsDeleted + "\n" +
		"Proceed? [y/N] "
	if prompt != want {
		t.Errorf("prompt = %q, want %q", prompt, want)
	}
	refusal := confirmationRefusal("clusters delete", withBackups).Error()
	wantRefusal := "clusters delete is destructive and requires confirmation. Re-run with --yes to proceed (target: cid=abc delete-backups=true). " + backupsDeleted
	if refusal != wantRefusal {
		t.Errorf("refusal = %q, want %q", refusal, wantRefusal)
	}

	plain := destructiveCall{target: "id=d2eow"}
	if got := confirmationPrompt("apps delete", plain); strings.Contains(got, "backup files") || !strings.HasSuffix(got, "deleted state).\nProceed? [y/N] ") {
		t.Errorf("prompt = %q, want no backup line", got)
	}
	if got, want := confirmationRefusal("apps delete", plain).Error(), "apps delete is destructive and requires confirmation. Re-run with --yes to proceed (target: id=d2eow)"; got != want {
		t.Errorf("refusal = %q, want %q", got, want)
	}
}
