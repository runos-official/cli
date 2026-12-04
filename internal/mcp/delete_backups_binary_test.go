package mcp

import (
	"encoding/json"
	"os/exec"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/backupfixture"
)

// Criterion 9: the built binary, with the fixture manifest as its command list, prints the
// help texts of both classes and the texts of the tool list. No live host is used.
func TestBuiltBinaryPrintsTheDeleteBackupsTexts(t *testing.T) {
	binPath := buildRunosBinaryForTest(t)
	c := backupfixture.New(t)
	c.SetupHome(t)

	run := func(stdin string, args ...string) string {
		t.Helper()
		cmd := exec.Command(binPath, args...)
		cmd.Stdin = strings.NewReader(stdin)
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("runos %v: %v\n%s", args, err, out)
		}
		return string(out)
	}

	const (
		itself = "With --delete-backups, this command deletes the backup files itself, after the owner delete."
		follow = "With --delete-backups, this command deletes the backup files only when you also pass --follow. Without --follow it deletes no backup file"
		prints = `run "runos follow <job-id>" afterwards, and it prints the delete command of each backup owner`
	)
	for _, tc := range []struct {
		argv             []string
		command, option  string
		holds, mustNotBe []string
	}{
		{argv: []string{"clusters", "delete"}, command: backupfixture.ClusterDeleteDescription, option: backupfixture.ClusterDeleteOptionText, holds: []string{itself}, mustNotBe: []string{follow}},
		{argv: []string{"services", "postgresql", "delete"}, command: backupfixture.ServiceDeleteDescription, option: backupfixture.ServiceDeleteOptionText, holds: []string{follow, prints}, mustNotBe: []string{itself}},
		{argv: []string{"services", "mysql", "delete"}, command: backupfixture.ServiceDeleteDescription, option: backupfixture.ServiceDeleteOptionText, holds: []string{follow, prints}, mustNotBe: []string{itself}},
	} {
		help := run("", append(tc.argv, "--help")...)
		t.Logf("runos %s --help:\n%s", strings.Join(tc.argv, " "), help)
		long, flags, found := strings.Cut(help, "\nUsage:")
		if !found || !strings.HasPrefix(long, tc.command) {
			t.Fatalf("help of %v does not start with the manifest text:\n%s", tc.argv, help)
		}
		var option string
		for _, line := range strings.Split(flags, "\n") {
			if strings.Contains(line, "--delete-backups ") && strings.Contains(line, strings.TrimSuffix(tc.option, ".")) {
				option = line
			}
		}
		for what, text := range map[string]string{"command help": long, "flag help": option} {
			for _, want := range tc.holds {
				if !strings.Contains(text, want) {
					t.Errorf("%s of %v lacks %q: %q", what, tc.argv, want, text)
				}
			}
			for _, unwanted := range tc.mustNotBe {
				if strings.Contains(text, unwanted) {
					t.Errorf("%s of %v holds %q: %q", what, tc.argv, unwanted, text)
				}
			}
		}
	}

	answers := run(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`+"\n", "mcp", "serve", "write")
	var listed struct {
		Result struct {
			Tools []Tool `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(answers)), &listed); err != nil {
		t.Fatalf("tools/list answer: %v\n%s", err, answers)
	}
	wanted := map[string]string{
		mcpClusterTool:          wantMCPDeletesBackups,
		mcpServiceTool:          wantMCPDeletesBackups + " " + wantMCPAfterJob,
		"services_mysql_delete": wantMCPDeletesBackups + " " + wantMCPAfterJob,
	}
	for _, tool := range listed.Result.Tools {
		want, ok := wanted[tool.Name]
		if !ok {
			continue
		}
		delete(wanted, tool.Name)
		property := tool.InputSchema.Properties["deleteBackups"].Description
		t.Logf("tool %s:\n%s\nproperty deleteBackups:\n%s", tool.Name, tool.Description, property)
		if !strings.Contains(tool.Description, ".\n\n"+want+"\n\nDESTRUCTIVE:") {
			t.Errorf("description of %s = %q, want %q between the manifest text and the notice", tool.Name, tool.Description, want)
		}
		if !strings.HasSuffix(property, ". "+want) {
			t.Errorf("property of %s = %q, want it to end with %q", tool.Name, property, want)
		}
	}
	if len(wanted) != 0 {
		t.Errorf("the tool list lacks %v", wanted)
	}
}
