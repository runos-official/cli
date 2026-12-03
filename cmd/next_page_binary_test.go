package cmd

import (
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/backupfixture"
)

// The printed next-page command is run as printed: the built binary, in a shell, against the
// fake Conductor. A required input that the first call took from a body on standard input must
// reach the second call too, because a shell cannot read that body again (finding 2362).

// shellRunos runs one shell command line in which `runos` is the built binary.
func shellRunos(t *testing.T, binary, line, stdin string) string {
	t.Helper()
	command := exec.Command("sh", "-c", line)
	command.Env = append(os.Environ(), "PATH="+filepath.Dir(binary)+string(os.PathListSeparator)+os.Getenv("PATH"))
	command.Stdin = strings.NewReader(stdin)
	out, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("%s: %v\n%s", line, err, out)
	}
	return string(out)
}

func nextPageLine(t *testing.T, output string) string {
	t.Helper()
	for _, line := range strings.Split(output, "\n") {
		if command, found := strings.CutPrefix(line, "Next page: "); found {
			return command
		}
	}
	t.Fatalf("no next-page command:\n%s", output)
	return ""
}

// queuePages serves three pages of one read: the first two name a next page. filters is the
// query of the first read, in the order that url.Values.Encode writes it.
func queuePages(c *backupfixture.Conductor, path, filters, body string) []string {
	queries := []string{filters}
	for _, cursor := range []string{"n2", "n3"} {
		query := "cursor=" + cursor
		if filters != "" {
			query += "&" + filters
		}
		queries = append(queries, query)
	}
	for i, cursor := range []string{`,"nextCursor":"n2"`, `,"nextCursor":"n3"`, ""} {
		target := path
		if queries[i] != "" {
			target += "?" + queries[i]
		}
		c.On(http.MethodGet, target, http.StatusOK, "{"+body+cursor+"}")
	}
	return queries
}

func TestThePrintedNextPageCommandRunsAsPrinted(t *testing.T) {
	binary := cursorGuardBinary(t)
	const (
		integration = "/" + backupfixture.AccountID + "/integrations/" + backupfixture.IntegrationID
		files       = integration + "/backup-files"
		owners      = integration + "/backup-owners"
		deletion    = integration + "/backup-deletions/del-1"
		filtered    = "ownerId=abc123&ownerKind=cluster"
		fileRows    = `"files":[],"notices":["n"]`
		results     = `"deletionId":"del-1","integrationId":"intg1","complete":true,"results":[]`
	)
	filterBody := "ownerKind: cluster\nownerId: abc123\n"
	bodyFile := filepath.Join(t.TempDir(), "list body.yaml")
	if err := os.WriteFile(bodyFile, []byte("integrationId: intg1\n"+filterBody), 0o600); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name, line, stdin, path, filters, body string
	}{
		{"files, every input on stdin", "runos integrations backup-files -f -", "integrationId: intg1\n" + filterBody, files, filtered, fileRows},
		{"owners, the integration on stdin", "runos integrations backup-owners -f -", "integrationId: intg1\n", owners, "", `"owners":[],"notices":["n"]`},
		{"a deletion, both ids on stdin", "runos integrations backup-deletions show -f -", "integrationId: intg1\ndeletionId: del-1\n", deletion, "", results},
		{"a deletion, the second id on stdin", "runos integrations backup-deletions show intg1 -f /dev/stdin", "deletionId: del-1\n", deletion, "", results},
		{"the integration as argument", "runos integrations backup-files intg1 -f -", filterBody, files, filtered, fileRows},
		{"a flag that wins over stdin", "runos integrations backup-files --integration-id intg1 --owner-kind cluster -f -", "ownerKind: service\nownerId: abc123\n", files, filtered, fileRows},
		{"a stdin value with a quote and a space", "runos integrations backup-files intg1 -f -", "ownerKind: cluster\nownerId: \"it's me\"\n", files, "ownerId=it%27s+me&ownerKind=cluster", fileRows},
		{"a body file that can be read again", "runos integrations backup-files -f '" + bodyFile + "'", "", files, filtered, fileRows},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newFollowFixture(t)
			queries := queuePages(c, tt.path, tt.filters, tt.body)
			second := nextPageLine(t, shellRunos(t, binary, tt.line, tt.stdin))
			// The next shell has no body to give: the command must carry what it needs.
			third := nextPageLine(t, shellRunos(t, binary, second, ""))
			last := shellRunos(t, binary, third, "")
			if strings.Contains(last, "Next page:") {
				t.Errorf("the last page names no next page:\n%s", last)
			}
			var got []string
			for _, r := range c.Requests(http.MethodGet, "/integrations/") {
				if r.Path != tt.path {
					t.Errorf("request path = %s, want %s", r.Path, tt.path)
				}
				got = append(got, r.RawQuery)
			}
			if strings.Join(got, " ") != strings.Join(queries, " ") {
				t.Errorf("queries = %q, want %q", got, queries)
			}
		})
	}
}
