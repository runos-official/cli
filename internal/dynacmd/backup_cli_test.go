package dynacmd

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/backupfixture"
	"github.com/runos-official/cli/internal/manifest"
	"github.com/spf13/cobra"
)

// These tests drive the commands that the builder makes from the fixture manifest, against
// the fake Conductor, so that they cover the whole path of a person's command.

type cliRun struct {
	stdout, stderr string
	err            error
}

func (r cliRun) all() string { return r.stdout + r.stderr }

func newBackupFixture(t *testing.T) *backupfixture.Conductor {
	t.Helper()
	c := backupfixture.New(t)
	c.SetupHome(t)
	return c
}

func runBackupCLI(t *testing.T, c *backupfixture.Conductor, args ...string) cliRun {
	t.Helper()
	return runBackupManifest(t, c, backupfixture.Manifest(), args...)
}

func runBackupManifest(t *testing.T, c *backupfixture.Conductor, m *manifest.Manifest, args ...string) cliRun {
	t.Helper()
	root := &cobra.Command{Use: "runos", SilenceErrors: true}
	root.AddCommand(NewBuilder(m, NewExecutor(c.URL)).BuildCommands()...)
	root.SetArgs(args)

	var run cliRun
	restoreOut, readOut := pipeStream(t, &os.Stdout)
	restoreErr, readErr := pipeStream(t, &os.Stderr)
	run.err = root.Execute()
	restoreOut()
	restoreErr()
	run.stdout, run.stderr = readOut(), readErr()
	return run
}

// pipeStream replaces a standard stream with a pipe that is read while the command runs, so
// that a long output cannot block the command.
func pipeStream(t *testing.T, stream **os.File) (restore func(), read func() string) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	previous := *stream
	*stream = w
	var buf bytes.Buffer
	done := make(chan struct{})
	go func() {
		_, _ = io.Copy(&buf, r)
		close(done)
	}()
	return func() { *stream = previous; _ = w.Close() }, func() string { <-done; return buf.String() }
}

func assertHolds(t *testing.T, text string, wanted ...string) {
	t.Helper()
	for _, w := range wanted {
		if !strings.Contains(text, w) {
			t.Errorf("output lacks %q:\n%s", w, text)
		}
	}
}

func assertLacks(t *testing.T, text string, unwanted ...string) {
	t.Helper()
	for _, u := range unwanted {
		if strings.Contains(text, u) {
			t.Errorf("output must not hold %q:\n%s", u, text)
		}
	}
}

func oneJSONDocument(t *testing.T, text string) map[string]any {
	t.Helper()
	decoder := json.NewDecoder(strings.NewReader(text))
	var document map[string]any
	if err := decoder.Decode(&document); err != nil {
		t.Fatalf("stdout is not a JSON document: %v\n%s", err, text)
	}
	if rest, _ := io.ReadAll(decoder.Buffered()); strings.TrimSpace(string(rest)) != "" || decoder.More() {
		t.Fatalf("stdout holds more than one document:\n%s", text)
	}
	return document
}

// sentDeletes returns the bodies of the delete requests that the fake received.
func sentDeletes(t *testing.T, c *backupfixture.Conductor) []map[string]string {
	t.Helper()
	var bodies []map[string]string
	for _, r := range c.DeleteRequests() {
		var body map[string]string
		if err := json.Unmarshal([]byte(r.Body), &body); err != nil {
			t.Fatalf("delete body %q: %v", r.Body, err)
		}
		bodies = append(bodies, body)
	}
	return bodies
}

// shellWords splits a printed command as a shell does.
func shellWords(t *testing.T, command string) []string {
	t.Helper()
	out, err := exec.Command("sh", "-c", `runos() { printf '%s\n' "$@"; }; `+command).Output()
	if err != nil {
		t.Fatalf("the printed command does not parse: %q: %v", command, err)
	}
	return strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
}

// printedCommand returns the command that follows prefix on one line of text.
func printedCommand(t *testing.T, text, prefix string) string {
	t.Helper()
	for _, line := range strings.Split(text, "\n") {
		if _, command, found := strings.Cut(line, prefix); found {
			return command
		}
	}
	t.Fatalf("no line holds %q:\n%s", prefix, text)
	return ""
}

const filesPath = "/" + backupfixture.AccountID + "/integrations/" + backupfixture.IntegrationID + "/backup-files"

func TestNextPageCommandRunsTheSameListWithTheSameFilters(t *testing.T) {
	c := newBackupFixture(t)
	c.On(http.MethodGet, filesPath+"?ownerId=abc123&ownerKind=cluster", http.StatusOK,
		`{"files":[{"key":"`+backupfixture.KeyOne+`","deletable":true}],"nextCursor":"it's next","warnings":["one warning"]}`)
	c.On(http.MethodGet, filesPath+"?cursor=it%27s+next&ownerId=abc123&ownerKind=cluster", http.StatusOK,
		`{"files":[],"notices":["n"]}`)

	first := runBackupCLI(t, c, "integrations", "backup-files", "intg1", "--owner-kind", "cluster", "--owner-id", "abc123")
	if first.err != nil {
		t.Fatal(first.err)
	}
	assertHolds(t, first.stdout, backupfixture.KeyOne)
	assertHolds(t, first.stderr, "Warning: one warning")

	command := printedCommand(t, first.stdout, "Next page: ")
	if !strings.HasPrefix(command, "runos integrations backup-files ") {
		t.Fatalf("not a runnable command: %q", command)
	}
	second := runBackupCLI(t, c, shellWords(t, command)...)
	if second.err != nil {
		t.Fatalf("the next-page command failed: %v", second.err)
	}
	requests := c.Requests(http.MethodGet, "/backup-files")
	if got := requests[len(requests)-1].RawQuery; got != "cursor=it%27s+next&ownerId=abc123&ownerKind=cluster" {
		t.Errorf("second page query = %q", got)
	}
	assertLacks(t, second.stdout, "Next page:")

	// A second next page replaces the cursor and does not add one.
	third := runBackupCLI(t, c, "integrations", "backup-files", "intg1", "--owner-kind", "cluster",
		"--owner-id", "abc123", "--cursor", "old")
	assertLacks(t, third.stdout, "'old'")
}

func TestNextPageCommandOfAnEmptyPage(t *testing.T) {
	c := newBackupFixture(t)
	c.On(http.MethodGet, "/acct1/integrations/intg1/backup-owners", http.StatusOK, `{"owners":[],"nextCursor":"c2","notices":["n"]}`)
	run := runBackupCLI(t, c, "integrations", "backup-owners", "intg1")
	assertHolds(t, run.stdout, "More pages exist", "Next page: runos integrations backup-owners 'intg1' --cursor 'c2'")
	assertLacks(t, run.stdout, "No items found", "No backup owners exist")
}

func TestNextPageCommandIsNotPartOfJSON(t *testing.T) {
	c := newBackupFixture(t)
	c.On(http.MethodGet, filesPath, http.StatusOK, `{"files":[],"nextCursor":"c2"}`)
	run := runBackupCLI(t, c, "integrations", "backup-files", "intg1", "--json")
	document := oneJSONDocument(t, run.stdout)
	if document["nextCursor"] != "c2" || len(document) != 2 {
		t.Errorf("--json changed the body: %s", run.stdout)
	}
	assertLacks(t, run.all(), "Next page:")
}

var ownerDelete = []string{"integrations", "backup-files", "delete", "intg1", "--owner-kind", "cluster", "--owner-id", "abc123", "--yes"}

func incompleteInTwoPages(t *testing.T, c *backupfixture.Conductor) {
	t.Helper()
	first := backupfixture.Finished("del-1", backupfixture.Deleted(backupfixture.KeyOne), backupfixture.Refused(backupfixture.KeyTwo))
	first.Refused, first.Skipped, first.NextCursor = 2, 7, "p2"
	first.ReasonCode, first.Reason = "interrupted", backupfixture.InterruptedReason
	second := first
	second.Results, second.NextCursor = []backupfixture.Result{backupfixture.Refused(backupfixture.KeyThree)}, ""
	c.Accept("del-1", backupfixture.DeleteJobID)
	c.DeletionJob(t, backupfixture.DeleteJobID, "completed", first)
	c.DeletionPage(t, "p2", second)
}

func TestFollowedBackupDeletePrintsEveryFileAndFailsWhenIncomplete(t *testing.T) {
	c := newBackupFixture(t)
	incompleteInTwoPages(t, c)
	run := runBackupCLI(t, c, append(slices.Clone(ownerDelete), "--follow")...)
	if run.err == nil || !strings.Contains(run.err.Error(), "not complete") {
		t.Fatalf("error = %v, want an incomplete delete", run.err)
	}
	assertHolds(t, run.stdout, backupfixture.KeyOne, backupfixture.KeyTwo, backupfixture.KeyThree,
		backupfixture.DeniedReason, backupfixture.InterruptedReason, "outcome:     deleted", "outcome:     refused",
		"deleted:     1", "refused:     2", "failed:      0", "skipped:     7")
	if got := len(c.Requests(http.MethodGet, "/backup-deletions/del-1")); got != 2 {
		t.Errorf("deletion reads = %d, want both pages", got)
	}
}

func TestFollowedBackupDeleteSucceedsWhenComplete(t *testing.T) {
	c := newBackupFixture(t)
	c.Accept("del-1", backupfixture.DeleteJobID)
	c.DeletionJob(t, backupfixture.DeleteJobID, "completed", backupfixture.Finished("del-1", backupfixture.Deleted(backupfixture.KeyOne)))
	run := runBackupCLI(t, c, append(slices.Clone(ownerDelete), "--follow")...)
	if run.err != nil {
		t.Fatal(run.err)
	}
	assertHolds(t, run.stdout, backupfixture.KeyOne, "complete:    yes", "skipped:     0")
}

func TestFollowedBackupDeleteWithJSONKeepsStdoutOneDocument(t *testing.T) {
	c := newBackupFixture(t)
	incompleteInTwoPages(t, c)
	run := runBackupCLI(t, c, append(slices.Clone(ownerDelete), "--follow", "--json")...)
	if run.err == nil {
		t.Fatal("an incomplete delete must fail")
	}
	if document := oneJSONDocument(t, run.stdout); document["deletionId"] != "del-1" || len(document) != 2 {
		t.Errorf("stdout must stay the response: %s", run.stdout)
	}
	assertHolds(t, run.stderr, backupfixture.KeyOne, backupfixture.KeyThree)
}

func TestBackupDeleteWithoutFollowPrintsTheIdsAndTheCommands(t *testing.T) {
	for _, jsonOutput := range []bool{false, true} {
		c := newBackupFixture(t)
		c.Accept("del-1", backupfixture.DeleteJobID)
		args := slices.Clone(ownerDelete)
		if jsonOutput {
			args = append(args, "--json")
		}
		run := runBackupCLI(t, c, args...)
		if run.err != nil {
			t.Fatal(run.err)
		}
		assertHolds(t, run.all(), "del-1", backupfixture.DeleteJobID,
			"Follow the job: runos follow '"+backupfixture.DeleteJobID+"'",
			"Read the result: runos integrations backup-deletions show 'intg1' 'del-1'")
		if jsonOutput {
			oneJSONDocument(t, run.stdout)
		}
		if got := c.Requests(http.MethodGet, "/jobs/"); len(got) != 0 {
			t.Errorf("without --follow no job is read: %v", got)
		}
	}
}

func TestFollowedBackupDeleteReadsTheDeletionAfterEveryTerminalState(t *testing.T) {
	complete := backupfixture.Finished("del-1", backupfixture.Deleted(backupfixture.KeyOne))
	partly := backupfixture.Finished("del-1", backupfixture.Refused(backupfixture.KeyTwo))
	tests := []struct {
		name, status string
		deletion     backupfixture.Deletion
		wantFailure  bool
	}{
		{"completed and complete", "completed", complete, false},
		{"completed and incomplete", "completed", partly, true},
		{"failed", "failed", partly, true},
		{"cancelled", "cancelled", partly, true},
		{"timed out", "timed_out", partly, true},
		{"failed although complete", "failed", complete, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newBackupFixture(t)
			c.Accept("del-1", backupfixture.DeleteJobID)
			c.DeletionJob(t, backupfixture.DeleteJobID, tt.status, tt.deletion)
			run := runBackupCLI(t, c, append(slices.Clone(ownerDelete), "--follow")...)
			if tt.wantFailure != (run.err != nil) {
				t.Fatalf("error = %v", run.err)
			}
			assertHolds(t, run.stdout, tt.deletion.Results[0].Key)
			if tt.status != "completed" {
				assertHolds(t, run.err.Error(), "job ended "+tt.status)
			}
		})
	}
}

func TestFollowedBackupDeleteStopsAtTheReadLimit(t *testing.T) {
	c := newBackupFixture(t)
	page := make([]backupfixture.Result, 600)
	for i := range page {
		page[i] = backupfixture.Deleted(backupfixture.KeyOne)
	}
	first := backupfixture.Finished("del-1", page...)
	first.Deleted, first.NextCursor = 1500, "p2"
	second := first
	second.NextCursor = "p3"
	c.Accept("del-1", backupfixture.DeleteJobID)
	c.DeletionJob(t, backupfixture.DeleteJobID, "completed", first)
	c.DeletionPage(t, "p2", second)

	run := runBackupCLI(t, c, append(slices.Clone(ownerDelete), "--follow")...)
	if run.err != nil {
		t.Fatal(run.err)
	}
	assertHolds(t, run.stdout, "300 results are not shown", "stops at 1000",
		"runos integrations backup-deletions show 'intg1' 'del-1' --cursor 'p3'")
	if got := len(c.Requests(http.MethodGet, "/backup-deletions/")); got != 2 {
		t.Errorf("deletion reads = %d, want 2", got)
	}
}

// Without the deletion read the CLI prints what the job result says, and no file from it.
func TestFollowedBackupDeleteWhenTheDeletionReadGivesNothing(t *testing.T) {
	withoutRead := func() *manifest.Manifest {
		m := backupfixture.Manifest()
		m.Commands = slices.DeleteFunc(m.Commands, func(c manifest.Command) bool { return c.Command == "integrations/backup-deletions/show" })
		return m
	}
	tests := []struct {
		name     string
		manifest *manifest.Manifest
		complete bool
		wantSaid string
	}{
		{"the read is refused, complete", backupfixture.Manifest(), true, "Forbidden: admin role required"},
		{"the read is refused, incomplete", backupfixture.Manifest(), false, "Forbidden: admin role required"},
		{"no read command, complete", withoutRead(), true, "no command that reads a deletion"},
		{"no read command, incomplete", withoutRead(), false, "no command that reads a deletion"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newBackupFixture(t)
			c.Accept("del-1", backupfixture.DeleteJobID)
			result := `{"backupDelete":{"deletionId":"del-1","integrationId":"intg1","complete":false,"deleted":3,"refused":2,"failed":0,"skipped":1},"results":[{"key":"key-in-a-job-result"}]}`
			if tt.complete {
				result = strings.Replace(result, `"complete":false`, `"complete":true`, 1)
			}
			c.Job(backupfixture.DeleteJobID, "completed", result)
			c.On(http.MethodGet, backupfixture.DeletionPath("del-1"), http.StatusForbidden, `{"error":"Forbidden: admin role required"}`)

			run := runBackupManifest(t, c, tt.manifest, append(slices.Clone(ownerDelete), "--follow")...)
			if tt.complete != (run.err == nil) {
				t.Fatalf("error = %v with complete %v", run.err, tt.complete)
			}
			assertHolds(t, run.stdout, "Backup deletion del-1 (integration intg1)", "deleted:     3", "refused:     2",
				"skipped:     1", "The files are not shown", tt.wantSaid)
			assertLacks(t, run.all(), "key-in-a-job-result")
		})
	}
}

// A job without the locator keeps the behaviour of before.
func TestFollowOfAnOrdinaryJobIsUnchanged(t *testing.T) {
	tests := []struct{ status, wantError string }{
		{"completed", ""},
		{"failed", "job failed: the job did not finish"},
	}
	for _, tt := range tests {
		c := newBackupFixture(t)
		c.On(http.MethodDelete, servicePath, http.StatusOK, `{"jobId":"`+backupfixture.ServiceJobID+`"}`)
		c.Job(backupfixture.ServiceJobID, tt.status, `{"other":"result"}`)
		run := runBackupCLI(t, c, "services", "postgresql", "delete", "ab123", "--yes", "--follow")
		got := ""
		if run.err != nil {
			got = run.err.Error()
		}
		if got != tt.wantError {
			t.Errorf("%s: error = %q, want %q", tt.status, got, tt.wantError)
		}
		assertLacks(t, run.all(), "backup", "Backup")
	}
}
