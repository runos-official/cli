package cmd

import (
	"encoding/json"
	"strings"
	"testing"
)

const removesTwo = `,"removesDomains":["web.example.com","50%.example.com"]`
const refusedByServer = `,"failure":{"code":"deploy.changes_refused","message":"deploy.changes_refused: 1 of 2 changes are not permitted.\n::stop-commands::x"}`

// followedVCSDeploy runs `runos deploy --app --sha --follow` against a
// deploy that the progress endpoint serves (FCR 3971).
func followedVCSDeploy(t *testing.T, end, more string, asJSON bool) string {
	t.Helper()
	w := newStateWorld(t)
	w.app["deployType"] = "vcs"
	w.progress = []int{200, 200}
	w.progressEnd = end
	w.progressMore = more
	flags := map[string]string{"cid": "k1", "yes": "true", "app": worldAppID, "sha": commitSHA, "follow": "true"}
	if asJSON {
		flags["json"] = "true"
	}
	return runMatrixDeploy(t, w, "", flags).out
}

func TestVCSDeploy_FollowTellsTheReasonAndTheRemovedDomains(t *testing.T) {
	t.Setenv("GITHUB_ACTIONS", "")
	out := followedVCSDeploy(t, "failed", removesTwo+refusedByServer, false)
	for _, want := range []string{
		"deployment failed: job failed: deploy.changes_refused: 1 of 2 changes are not permitted. ::stop-commands::x",
		"Warning: This deploy removes 2 custom domain(s): web.example.com, 50%.example.com.",
	} {
		if strings.Count(out, want) != 1 {
			t.Errorf("want %q once in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "::warning::") || strings.Contains(out, "\n::stop-commands::") {
		t.Errorf("a workflow command outside GitHub Actions, or one that the server started:\n%s", out)
	}
	if strings.Index(out, "This deploy removes") > strings.LastIndex(out, "failed") {
		t.Errorf("the warning comes after the end:\n%s", out)
	}
}

func TestVCSDeploy_FollowInGitHubActionsAnnotates(t *testing.T) {
	t.Setenv("GITHUB_ACTIONS", "true")
	out := followedVCSDeploy(t, "failed", removesTwo+refusedByServer, false)
	for _, want := range []string{
		"\n::warning::This deploy removes 2 custom domain(s): web.example.com, 50%25.example.com.",
		"\n::error::Deployment failed: job failed: deploy.changes_refused: 1 of 2 changes are not permitted. ::stop-commands::x\n",
	} {
		if strings.Count(out, want) != 1 {
			t.Errorf("want %q once in:\n%s", want, out)
		}
	}
}

// An older Conductor sends neither field, and a Conductor that does not
// name the reason sends job.failed: both name the job to open.
func TestVCSDeploy_FollowWithNoNamedReasonNamesTheJob(t *testing.T) {
	t.Setenv("GITHUB_ACTIONS", "")
	for name, more := range map[string]string{
		"old server": "",
		"job.failed": `,"removesDomains":[],"failure":{"code":"job.failed","message":"job failed, see job job-1 in the Console"}`,
	} {
		out := followedVCSDeploy(t, "failed", more, false)
		if !strings.Contains(out, "deployment failed: job failed, see job job-1 in the Console\n") || strings.Contains(out, "custom domain") {
			t.Errorf("%s:\n%s", name, out)
		}
	}
}

func jsonOnStdout(t *testing.T, out string) map[string]any {
	t.Helper()
	_, rest, _ := strings.Cut(out, "== stdout ==\n")
	stdout, _, _ := strings.Cut(rest, "== stderr ==\n")
	var doc map[string]any
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("stdout is not one JSON document: %v\n%s", err, out)
	}
	return doc
}

func TestVCSDeploy_FollowJSONHasTheSameFields(t *testing.T) {
	t.Setenv("GITHUB_ACTIONS", "")
	failed := jsonOnStdout(t, followedVCSDeploy(t, "failed", removesTwo+refusedByServer, true))
	if reason, _ := failed["failure"].(map[string]any); reason["code"] != "deploy.changes_refused" || len(failed["removesDomains"].([]any)) != 2 {
		t.Errorf("failed deploy: %v", failed)
	}
	done := jsonOnStdout(t, followedVCSDeploy(t, "completed", removesTwo, true))
	if _, has := done["failure"]; has || len(done["removesDomains"].([]any)) != 2 {
		t.Errorf("completed deploy: %v", done)
	}
	old := jsonOnStdout(t, followedVCSDeploy(t, "failed", "", true))
	for _, key := range []string{"failure", "removesDomains"} {
		if _, has := old[key]; has {
			t.Errorf("%s with an older server: %v", key, old)
		}
	}
}
