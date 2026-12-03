package dynacmd

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/backupfixture"
	"github.com/runos-official/cli/internal/manifest"
	"github.com/spf13/cobra"
)

// The paths on which a delete of backup files cannot be seen to its end.

func TestFollowedBackupDeleteWhenALaterPageCannotBeRead(t *testing.T) {
	for _, complete := range []bool{true, false} {
		c := newBackupFixture(t)
		first := backupfixture.Finished("del-1", backupfixture.Deleted(backupfixture.KeyOne))
		first.Complete, first.Deleted, first.NextCursor = complete, 2, "p2"
		c.Accept("del-1", backupfixture.DeleteJobID)
		c.DeletionJob(t, backupfixture.DeleteJobID, "completed", first)
		c.On(http.MethodGet, backupfixture.DeletionPath("del-1")+"?cursor=p2", http.StatusInternalServerError, `{"error":"page lost"}`)

		run := runBackupCLI(t, c, append(slices.Clone(ownerDelete), "--follow")...)

		if complete != (run.err == nil) {
			t.Errorf("error = %v with complete %v", run.err, complete)
		}
		assertHolds(t, run.stdout, backupfixture.KeyOne, "The rest of the results could not be read: page lost",
			"Read the next page: runos integrations backup-deletions show 'intg1' 'del-1' --cursor 'p2'")
	}
}

func TestFollowedBackupDeleteStopsAtACursorThatDoesNotMove(t *testing.T) {
	c := newBackupFixture(t)
	first := backupfixture.Finished("del-1", backupfixture.Deleted(backupfixture.KeyOne))
	first.Deleted, first.NextCursor = 5, "p2"
	c.Accept("del-1", backupfixture.DeleteJobID)
	c.DeletionJob(t, backupfixture.DeleteJobID, "completed", first)
	c.DeletionPage(t, "p2", first)

	run := runBackupCLI(t, c, append(slices.Clone(ownerDelete), "--follow")...)

	if run.err != nil {
		t.Fatal(run.err)
	}
	assertHolds(t, run.stdout, "3 results are not shown")
	if got := len(c.Requests(http.MethodGet, "/backup-deletions/")); got != 2 {
		t.Errorf("deletion reads = %d, want 2", got)
	}
}

func TestFollowedServiceDeleteWithBackupsAndJSONKeepsStdoutOneDocument(t *testing.T) {
	c := newBackupFixture(t)
	serviceAnswer(t, c, "completed", nil, backupfixture.ServiceOwner())
	c.Accept("del-2", backupfixture.SecondJobID)
	c.DeletionJob(t, backupfixture.SecondJobID, "completed", backupfixture.Finished("del-2", backupfixture.Refused(backupfixture.KeyThree)))

	run := runBackupCLI(t, c, append(slices.Clone(serviceDelete), "--follow", "--json")...)

	if run.err == nil {
		t.Fatal("an incomplete deletion must give a non-zero exit")
	}
	if document := oneJSONDocument(t, run.stdout); document["jobId"] != backupfixture.ServiceJobID || len(document) != 1 {
		t.Errorf("stdout must stay the response: %s", run.stdout)
	}
	assertHolds(t, run.stderr, backupfixture.KeyThree, backupfixture.DeniedReason)
}

func TestFollowedBackupDeleteWhoseJobCannotBeRead(t *testing.T) {
	c := newBackupFixture(t)
	c.Accept("del-1", backupfixture.DeleteJobID)
	run := runBackupCLI(t, c, append(slices.Clone(ownerDelete), "--follow")...)
	if run.err == nil {
		t.Fatal("a job that cannot be followed is not a success")
	}
	assertHolds(t, run.stdout, "Follow the job: runos follow '"+backupfixture.DeleteJobID+"'",
		"Read the result: runos integrations backup-deletions show 'intg1' 'del-1'")
}

func TestOwnerDeleteWhenOneStepCannotBeSeenToItsEnd(t *testing.T) {
	tests := []struct {
		name     string
		queue    func(c *backupfixture.Conductor)
		wantSaid []string
	}{
		{
			name: "the delete answer names no job",
			queue: func(c *backupfixture.Conductor) {
				c.On(http.MethodPost, backupfixture.DeletePath, http.StatusAccepted, `{}`)
			},
			wantSaid: []string{"names no deletion and job"},
		},
		{
			name:  "the job cannot be read",
			queue: func(c *backupfixture.Conductor) { c.Accept("del-1", backupfixture.DeleteJobID) },
			wantSaid: []string{"was not followed to its end", "runos follow '" + backupfixture.DeleteJobID + "'",
				"runos integrations backup-deletions show 'intg1' 'del-1'"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newBackupFixture(t)
			clusterAnswer(t, c, nil, backupfixture.ClusterOwner(), backupfixture.ServiceOwner())
			tt.queue(c)
			c.Accept("del-2", backupfixture.SecondJobID)
			c.DeletionJob(t, backupfixture.SecondJobID, "completed", backupfixture.Finished("del-2", backupfixture.Deleted(backupfixture.KeyThree)))

			run := runBackupCLI(t, c, clusterDelete...)

			if run.err == nil || !strings.Contains(run.err.Error(), "1 of 2") {
				t.Fatalf("error = %v", run.err)
			}
			assertHolds(t, run.stdout, append(tt.wantSaid, backupfixture.KeyThree)...)
		})
	}
}

// The printed read command runs and shows each key in full.
func TestThePrintedReadCommandRuns(t *testing.T) {
	c := newBackupFixture(t)
	c.Accept("del-1", backupfixture.DeleteJobID)
	c.DeletionJob(t, backupfixture.DeleteJobID, "completed", backupfixture.Finished("del-1", backupfixture.Refused(backupfixture.KeyTwo)))
	first := runBackupCLI(t, c, ownerDelete...)
	read := runBackupCLI(t, c, shellWords(t, printedCommand(t, first.stdout, "Read the result: "))...)
	if read.err != nil {
		t.Fatal(read.err)
	}
	assertHolds(t, read.stdout, backupfixture.KeyTwo, backupfixture.DeniedReason)
}

// A body read from standard input cannot be read again, so the next-page command writes its
// values as flags. Other flags keep their form.
func TestNextPageCommandWritesTheFlagsThatWereSet(t *testing.T) {
	cmdDef := manifest.Command{Input: &manifest.Input{Fields: []manifest.Field{
		{Name: "ownerKind", Type: "string"}, {Name: "pageSize", Type: "integer", Default: 50},
		{Name: "tags", Type: "array", Default: []any{}}, {Name: "all", Type: "boolean"}, {Name: "cursor", Type: "string"},
	}}}
	newCommand := func() *cobra.Command {
		c := &cobra.Command{Use: "list"}
		c.Flags().String("file", "", "")
		c.Flags().String("owner-kind", "", "")
		c.Flags().StringArray("tags", nil, "")
		c.Flags().Bool("all", false, "")
		c.Flags().String("cursor", "", "")
		c.Flags().Bool("yes", false, "")
		return c
	}
	tests := []struct {
		name   string
		set    map[string][]string
		inputs map[string]any
		want   string
	}{
		{
			name: "repeated and boolean flags",
			set:  map[string][]string{"tags": {"a b", "c"}, "all": {"false"}, "cursor": {"old"}, "yes": {"true"}},
			want: "Next page: list --all=false --tags 'a b' --tags 'c' --cursor 'next'\n",
		},
		{
			name:   "a body from standard input",
			set:    map[string][]string{"file": {"-"}},
			inputs: map[string]any{"ownerKind": "cluster", "pageSize": 50, "tags": []any{"a", "b c"}, "cursor": "old"},
			want:   "Next page: list --owner-kind='cluster' --tags='a' --tags='b c' --cursor 'next'\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newCommand()
			for name, values := range tt.set {
				for _, value := range values {
					if err := c.Flags().Set(name, value); err != nil {
						t.Fatal(err)
					}
				}
			}
			var out strings.Builder
			printNextPage(&out, c, nil, cmdDef, tt.inputs, []byte(`{"nextCursor":"next"}`))
			if out.String() != tt.want {
				t.Errorf("got  %q\nwant %q", out.String(), tt.want)
			}
		})
	}
}
