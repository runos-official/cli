package dynacmd

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/backupfixture"
	"github.com/runos-official/cli/internal/manifest"
)

// The two classes of owner delete, taken from the manifest and from nothing else: whether the
// command answers a job.
type backupDelete struct {
	cmdDef     manifest.Command
	answersJob bool
}

// backupDeletes returns every command of the fixture manifest that declares deleteBackups. It
// fails the test unless the fixture holds both classes.
func backupDeletes(t *testing.T) []backupDelete {
	t.Helper()
	var found []backupDelete
	classes := map[bool]int{}
	for _, c := range backupfixture.Manifest().Commands {
		if DeclaresDeleteBackups(c) {
			found = append(found, backupDelete{cmdDef: c, answersJob: AnswersJob(c)})
			classes[AnswersJob(c)]++
		}
	}
	if classes[true] < 2 || classes[false] < 1 {
		t.Fatalf("classes of the fixture = %v, want a delete without a job and the job class as a field and as a flag", classes)
	}
	return found
}

func manifestOptionText(cmdDef manifest.Command) string {
	for _, f := range cmdDef.Input.Fields {
		if f.Name == "deleteBackups" {
			return f.Description
		}
	}
	for _, f := range cmdDef.Input.Flags {
		if f.Name == "deleteBackups" {
			return f.Description
		}
	}
	return ""
}

const (
	wantHelpDeletesItself = "The text above describes the API request. With --delete-backups, this command deletes the backup files itself, after the owner delete. The delete is permanent: nobody can restore the files."

	wantHeldSentence = "If the delete needs an approval, this call deletes no backup file, even with --follow: delete the files by owner after the service is gone."

	wantHelpNeedsFollow = `The text above describes the API request. With --delete-backups, this command deletes the backup files only when you also pass --follow. Without --follow it deletes no backup file: run "runos follow <job-id>" afterwards, and it prints the delete command of each backup owner. A delete is permanent: nobody can restore the files. ` + wantHeldSentence

	wantNoFollow = `This call deletes no backup file, because it has no --follow. Add --follow to delete them with this call, or run "runos follow <job-id>" afterwards: it prints the delete command of each backup owner.`
)

// Criteria 2 and 3: the command help and the help of --delete-backups hold the manifest text,
// then what this client does, by the class of the command.
func TestDeleteBackupsHelpOfEveryDeclaringCommand(t *testing.T) {
	for _, d := range backupDeletes(t) {
		t.Run(d.cmdDef.Command, func(t *testing.T) {
			want := wantHelpDeletesItself
			if d.answersJob {
				want = wantHelpNeedsFollow
			}
			leaf := leafFor(d.cmdDef, "http://localhost:0")

			if got := d.cmdDef.Description + "\n\n" + want; leaf.Long != got {
				t.Errorf("command help = %q, want %q", leaf.Long, got)
			}
			flag := leaf.Flags().Lookup("delete-backups")
			if flag == nil {
				t.Fatal("no --delete-backups flag")
			}
			if got := manifestOptionText(d.cmdDef); !strings.HasPrefix(flag.Usage, strings.TrimSuffix(got, ".")) || !strings.HasSuffix(flag.Usage, ". "+want) {
				t.Errorf("flag help = %q, want the manifest text %q, then %q", flag.Usage, got, want)
			}
			if strings.ContainsAny(flag.Usage, "`\n") {
				t.Errorf("flag help %q must be one line with no backquote", flag.Usage)
			}
			// The short help of the command list stays the first sentence of the manifest.
			if leaf.Short != firstSentence(d.cmdDef.Description) {
				t.Errorf("short help = %q", leaf.Short)
			}
		})
	}
}

// Criterion 7: a command without the option keeps the help that the manifest gives it.
func TestHelpOfADeleteWithoutTheOptionIsUnchanged(t *testing.T) {
	newBackupFixture(t)
	cmdDef := fixtureCommand(t, "things/{id}/delete")
	leaf := leafFor(cmdDef, "http://localhost:0")
	if leaf.Long != backupfixture.PlainDeleteDescription {
		t.Errorf("command help = %q, want the manifest text alone", leaf.Long)
	}
	if leaf.Flags().Lookup("delete-backups") != nil {
		t.Error("the command has no --delete-backups flag")
	}
	if got := leaf.Flags().Lookup("force").Usage; got != "Delete without a wait." {
		t.Errorf("flag help = %q, want it unchanged", got)
	}
	call, err := describeCall(t, cmdDef, "abc")
	if err != nil {
		t.Fatal(err)
	}
	if call.backups != "" {
		t.Errorf("confirmation = %q, want nothing about backup files", call.backups)
	}
}

// Criteria 5 and 6: the confirmation of every declaring command, by class, option and
// --follow. The sentence of a delete that deletes the files in this call stays as before; a
// job delete adds the case of an approval after it.
func TestDeleteBackupsConfirmationOfEveryDeclaringCommand(t *testing.T) {
	newBackupFixture(t)
	for _, d := range backupDeletes(t) {
		type confirmation struct {
			argv []string
			want string
		}
		cases := []confirmation{
			{argv: []string{"abc"}, want: backupsStay},
			{argv: []string{"abc", "--delete-backups=false"}, want: backupsStay},
		}
		if d.answersJob {
			cases = append(cases,
				confirmation{argv: []string{"abc", "--follow"}, want: backupsStay},
				confirmation{argv: []string{"abc", "--delete-backups", "--follow"}, want: backupsDeleted + " " + wantHeldSentence},
				confirmation{argv: []string{"abc", "--delete-backups"}, want: wantNoFollow + " " + wantHeldSentence},
				confirmation{argv: []string{"abc", "--delete-backups", "--follow=false"}, want: wantNoFollow + " " + wantHeldSentence},
			)
		} else {
			cases = append(cases, confirmation{argv: []string{"abc", "--delete-backups"}, want: backupsDeleted})
		}
		for _, tc := range cases {
			t.Run(d.cmdDef.Command+" "+strings.Join(tc.argv, " "), func(t *testing.T) {
				argv := slices.Clone(tc.argv)
				// A command whose own argument is the cluster takes no second cluster.
				if d.cmdDef.Input.Fields[0].Name != "cid" {
					argv = append(argv, "--cid", "abc123")
				}
				call, err := describeCall(t, d.cmdDef, argv...)
				if err != nil {
					t.Fatal(err)
				}
				if call.backups != tc.want {
					t.Errorf("confirmation = %q, want %q", call.backups, tc.want)
				}
			})
		}
	}
}

// Criterion 1: the rule reads the manifest. The files that hold it name no command.
func TestDeleteBackupsRuleHoldsNoCommandName(t *testing.T) {
	for _, path := range []string{"delete_backups_text.go", "destructive_backups.go", "../mcp/delete_backups_text.go"} {
		source, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		names := []string{"services/", "services_", "clusters/", "clusters_", "postgresql", "mysql"}
		for _, c := range backupfixture.Manifest().Commands {
			names = append(names, `"`+c.Command+`"`)
		}
		for _, name := range names {
			if strings.Contains(string(source), name) {
				t.Errorf("%s names a command: %q", path, name)
			}
		}
	}
}

func TestAfterManifestText(t *testing.T) {
	for _, tc := range []struct{ text, want string }{
		{text: "", want: "Added."},
		{text: "  ", want: "Added."},
		{text: "Manifest text.", want: "Manifest text. Added."},
		{text: "Manifest text", want: "Manifest text. Added."},
		{text: "Manifest text.\n", want: "Manifest text. Added."},
		{text: "Is it?", want: "Is it? Added."},
	} {
		if got := AfterManifestText(tc.text, "Added."); got != tc.want {
			t.Errorf("AfterManifestText(%q) = %q, want %q", tc.text, got, tc.want)
		}
	}
}
