package cmd

import (
	"net/http"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/apps"
	"github.com/runos-official/cli/internal/deploy"
)

const (
	tagsGo         = "WARNING: this deploy will REMOVE the following node tag(s)"
	tagReadRefusal = "cannot read which node tags the app has"
	// The lines that the CLI writes for an app without a resource class. With
	// them only the tags can differ from the server.
	zeroResources = "cpuRequestMc: 0\ncpuLimitMc: 0\nmemoryRequestMb: 0\nmemoryLimitMb: 0\n"
)

// nodeTagWorld is an app with two node tags on the server.
func nodeTagWorld(t *testing.T) *stateWorld {
	w := domainDriftWorld(t, keepsOnUpload())
	w.app["nodeAffinityTags"] = []any{"gpu", "disk:ssd"}
	return w
}

// FCR 4107: somebody added a node tag on the server, and a deploy with an older
// runos.yaml removed it without a word. The deploy now names each tag that goes.
func TestADeployNamesTheNodeTagsThatItRemoves(t *testing.T) {
	for _, tc := range []struct {
		name, line, removes, sent string
		uploadStops               bool // at the drift gate, as before
	}{
		{"the last one is gone", "nodeAffinityTags: [gpu]\n", "disk:ssd", `"nodeAffinityTags":["gpu"]`, false},
		{"the first one is gone", "nodeAffinityTags: ['disk:ssd']\n", "gpu", `"nodeAffinityTags":["disk:ssd"]`, false},
		{"one is replaced", "nodeAffinityTags: [gpu, arm]\n", "disk:ssd", `"nodeAffinityTags":["gpu","arm"]`, false},
		{"empty list", "nodeAffinityTags: []\n", "gpu disk:ssd", `"nodeAffinityTags":[]`, false},
		{"every tag", "nodeAffinityTags: [gpu, 'disk:ssd']\n", "", `"nodeAffinityTags":["gpu","disk:ssd"]`, false},
		{"every tag and a new one", "nodeAffinityTags: [gpu, 'disk:ssd', arm]\n", "", `"nodeAffinityTags":["gpu","disk:ssd","arm"]`, false},
		{"no line", "", "gpu disk:ssd", "", true},
		{"a line without a value", "nodeAffinityTags:\n", "gpu disk:ssd", "", true},
	} {
		for _, kind := range deployKinds {
			for _, flag := range []string{"none", "yes", "force"} {
				t.Run(tc.name+"/"+kind.name+"/"+flag, func(t *testing.T) {
					w := nodeTagWorld(t)
					flags := map[string]string{}
					if flag != "none" {
						flags[flag] = "true"
					}
					stderr, err := kind.run(t, w, silentPorts+zeroResources+tc.line, flags)
					sent := w.count(kind.route)

					if upload := kind.name == "upload"; upload && tc.uploadStops && flag != "force" {
						if err == nil || !strings.Contains(err.Error(), "upstream drift detected") || sent != 0 {
							t.Errorf("err = %v, deploys sent = %d; want the drift gate to stop", err, sent)
						}
						return
					} else if len(strings.Fields(tc.removes)) == 2 && flag != "force" {
						if err == nil || !strings.Contains(err.Error(), "without a node tag") || sent != 0 || namedUnder(stderr, tagsGo) != tc.removes {
							t.Errorf("err = %v, deploys sent = %d; want a stop that names both tags\n%s", err, sent, stderr)
						}
						return
					} else if upload && sent == 1 {
						body := w.prepareBodies[0]
						if tc.sent == "" && strings.Contains(body, "nodeAffinityTags") || !strings.Contains(body, tc.sent) {
							t.Errorf("sent %s\nwant %q", body, tc.sent)
						}
					}
					if err != nil || sent != 1 {
						t.Fatalf("err = %v, deploys sent = %d, want one deploy\n%s", err, sent, stderr)
					}
					if got := namedUnder(stderr, tagsGo); got != tc.removes {
						t.Errorf("named = %q, want %q\n%s", got, tc.removes, stderr)
					}
					why := map[string]string{"none": "stdin is not a terminal", "yes": "--yes passed; proceeding", "force": "--force passed; proceeding"}[flag]
					if strings.Contains(stderr, why) != (tc.removes != "") {
						t.Errorf("want %q only when a tag goes\n%s", why, stderr)
					}
					if read := strings.Contains(stderr, "The deploy reads the one in the commit."); read != (kind.name == "commit" && tc.removes != "") {
						t.Errorf("the note about the commit is shown = %v\n%s", read, stderr)
					}
				})
			}
		}
	}
}

// FCR 4108: a server that reports nodeTagsPreserved keeps the tags when there is
// no line, so nothing stops, nothing is named and nobody is asked. A list still
// is the whole set. The server of the test above does not report it.
func TestADeployKeepsTheNodeTagsWithoutALineWhenTheServerSaysSo(t *testing.T) {
	for _, tc := range []struct{ name, line, removes, sent string }{
		{"no line", "", "", ""},
		{"a line without a value", "nodeAffinityTags:\n", "", ""},
		{"empty list", "nodeAffinityTags: []\n", "gpu disk:ssd", `"nodeAffinityTags":[]`},
		{"one fewer", "nodeAffinityTags: [gpu]\n", "disk:ssd", `"nodeAffinityTags":["gpu"]`},
	} {
		for _, kind := range deployKinds {
			for _, flag := range []string{"yes", "force"} {
				t.Run(tc.name+"/"+kind.name+"/"+flag, func(t *testing.T) {
					w := nodeTagWorld(t)
					w.capabilities["nodeTagsPreserved"] = true
					stderr, err := kind.run(t, w, silentPorts+tc.line, map[string]string{flag: "true"})
					if got := namedUnder(stderr, tagsGo); got != tc.removes {
						t.Errorf("named = %q, want %q\n%s", got, tc.removes, stderr)
					}
					if stops := tc.name == "empty list" && flag == "yes"; stops {
						if err == nil || w.count(kind.route) != 0 {
							t.Errorf("err = %v, deploys sent = %d, want a stop", err, w.count(kind.route))
						}
						return
					}
					if err != nil || w.count(kind.route) != 1 {
						t.Fatalf("err = %v, deploys sent = %d, want one deploy\n%s", err, w.count(kind.route), stderr)
					}
					if strings.Contains(stderr, "nodeAffinityTags (") {
						t.Errorf("the drift part speaks of the tags\n%s", stderr)
					}
					if kind.name == "upload" {
						if body := w.prepareBodies[0]; !strings.Contains(body, tc.sent) || tc.sent == "" && strings.Contains(body, "nodeAffinityTags") {
							t.Errorf("sent %s\nwant %q", body, tc.sent)
						}
					}
				})
			}
		}
	}
}

// At a terminal the deploy asks, and the answer n changes nothing.
func TestADeployAsksBeforeItRemovesANodeTag(t *testing.T) {
	for _, kind := range deployKinds {
		t.Run(kind.name, func(t *testing.T) {
			w := nodeTagWorld(t)
			answerInTerminal(t, "n")
			stderr, err := kind.run(t, w, silentPorts+"nodeAffinityTags: [gpu]\n", nil)
			if !strings.Contains(stderr, "Proceed with removal?") {
				t.Errorf("the CLI did not ask\n%s", stderr)
			}
			if err == nil || err.Error() != "deploy cancelled to keep the node tag(s); nothing changed" || w.count(kind.route) != 0 {
				t.Errorf("err = %v, deploys sent = %d; want the reason and no deploy", err, w.count(kind.route))
			}
		})
	}
}

// The server clears the tags and the strategy when runos.yaml has no line for
// them, so --force must not say that it keeps them.
func TestForceSaysThatTagsAndStrategyWithoutALineAreCleared(t *testing.T) {
	w := nodeTagWorld(t)
	w.app["deploymentStrategy"] = "recreate"
	run := runDeployInWorld(t, w, domainDriftHead+silentPorts+zeroResources, map[string]string{"force": "true"})
	if run.err != nil || strings.Contains(run.stderr, "Preserved server-side") {
		t.Errorf("err = %v; want a deploy that says nothing about kept fields\n%s", run.err, run.stderr)
	}
	_, cleared, _ := strings.Cut(run.stderr, "WILL be cleared by this deploy")
	for _, field := range []string{"- nodeAffinityTags (2 entries)", `- deploymentStrategy ("recreate")`} {
		if !strings.Contains(cleared, field) {
			t.Errorf("%q is not said to be cleared\n%s", field, run.stderr)
		}
	}
}

// The change list of the server says only that the tags change.
func TestADryRunNamesTheNodeTagsAndDoesNotAsk(t *testing.T) {
	w := nodeTagWorld(t)
	w.capabilities["decideOnly"] = true
	w.decideBody = contractCFixture(t, "decide_permit.json")
	answerInTerminal(t, "n")
	run := runDeployInWorld(t, w, domainDriftHead+silentPorts+"nodeAffinityTags: [gpu]\n", map[string]string{"dry-run": "true"})
	if run.err != nil || namedUnder(run.stderr, tagsGo) != "disk:ssd" || strings.Contains(run.stderr, "Proceed with removal?") {
		t.Errorf("err = %v; want the tag named and no question\n%s", run.err, run.stderr)
	}
}

// A server from before deploy-state gives the tags with the app.
func TestADeployThatCannotReadTheNodeTagsIsRefused(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		yaml   string
		names  string
	}{
		{"it answers", 0, "nodeAffinityTags: [gpu]\n", "disk:ssd"},
		{"500", 500, "nodeAffinityTags: [gpu]\n", ""},
		{"500, no line", 500, "", ""},
	} {
		for _, flag := range []string{"yes", "force"} {
			for _, kind := range deployKinds {
				t.Run(tc.name+"/"+kind.name+"/"+flag, func(t *testing.T) {
					w := nodeTagWorld(t)
					// No domain, so that only the tags can stop the deploy.
					w.app["servicePortMappings"] = []any{map[string]any{"port": 3000, "standardHttps": true}, map[string]any{"port": 4000, "standardHttps": true}}
					w.accountDomains, w.appDomains = nil, nil
					w.stateStatus = http.StatusNotFound
					w.status[routeApp] = tc.status
					stderr, err := kind.run(t, w, silentPorts+tc.yaml, map[string]string{flag: "true"})
					if tc.status == 0 || flag == "force" {
						if err != nil || w.count(kind.route) != 1 || namedUnder(stderr, tagsGo) != tc.names {
							t.Errorf("err = %v, deploys sent = %d; want a deploy that names %q\n%s", err, w.count(kind.route), tc.names, stderr)
						}
						if skipped := strings.Contains(stderr, "Warning: node-tag check skipped"); skipped != (tc.status != 0) {
							t.Errorf("says that the check was skipped = %v\n%s", skipped, stderr)
						}
						return
					}
					if err == nil || !strings.Contains(err.Error(), tagReadRefusal) || !strings.Contains(err.Error(), "--force") || w.count(kind.route) != 0 {
						t.Errorf("err = %v, deploys sent = %d; want a refusal that names --force", err, w.count(kind.route))
					}
					if n := w.count(routeApp); kind.name == "commit" && n != 3 {
						t.Errorf("reads of the app = %d, want 3: a short fault gets time to pass", n)
					}
				})
			}
		}
	}
}

// An app that is not there has no tags. The deploy says what is wrong.
func TestAMissingAppIsNotAFailedReadOfTheNodeTags(t *testing.T) {
	w := nodeTagWorld(t)
	w.stateStatus = http.StatusNotFound
	w.status[routeApp] = http.StatusNotFound
	stderr, err := tryVCSYamlDeploy(t, w, silentPorts, map[string]string{"yes": "true"})
	if err != nil || w.count(routeVCSDeploy) != 1 {
		t.Errorf("err = %v, deploys sent = %d; want the deploy request\n%s", err, w.count(routeVCSDeploy), stderr)
	}
}

// runos apps diff asks nothing, so there a shorter list stays a difference. No
// line is one only when a deploy removes the tags then.
func TestAppsDiffAndTheNodeTagsThatRunosYamlLeavesOut(t *testing.T) {
	const line = "nodeAffinityTags:\n    - gpu\n    - disk:ssd\n"
	for _, tc := range []struct {
		name, text, note  string
		keeps, drift      bool
		deployType, inOut string
	}{
		{name: "one fewer", text: strings.Replace(line, "    - disk:ssd\n", "", 1), keeps: true, drift: true, inOut: "disk:ssd"},
		{name: "empty list", text: "nodeAffinityTags: []\n", keeps: true, drift: true, inOut: "disk:ssd"},
		{name: "no line, the server keeps them", keeps: true, note: "node tags that stay, not in runos.yaml: gpu, disk:ssd. A deploy keeps them; runos apps sync removes them."},
		{name: "no line, the server keeps them, commit", keeps: true, deployType: "vcs", note: "node tags that stay, not in runos.yaml: gpu, disk:ssd. A deploy keeps them; runos apps sync removes them."},
		{name: "no line, the server does not say it", drift: true, inOut: "disk:ssd"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := nodeTagWorld(t)
			w.capabilities["nodeTagsPreserved"] = tc.keeps
			if tc.deployType != "" {
				w.app["deployType"] = tc.deployType
			}
			srv := w.serve()
			pulled := pulledWithoutDomains(t, w, false)
			text := strings.Replace(pulled, line, tc.text, 1)
			if text == pulled {
				t.Fatalf("no %q in\n%s", line, pulled)
			}
			path := writeDeployFixture(t, text)
			localApp, err := apps.LoadLocalApp(path)
			if err != nil {
				t.Fatal(err)
			}
			report, err := buildAppsDiff(apps.NewService(srv.URL, "tok", "k1", "acc1"), deploy.NewService(srv.URL, "tok", "k1", "acc1"), localApp, path)
			if err != nil {
				t.Fatal(err)
			}
			if report.HasDrift() != tc.drift || !strings.Contains(report.YAML.UnifiedDiff, tc.inOut) {
				t.Errorf("drift = %v, want %v with %q\n%s", report.HasDrift(), tc.drift, tc.inOut, report.YAML.UnifiedDiff)
			}
			notes := strings.Join(report.Notes, "\n")
			if got := strings.Contains(notes, "node tags that stay"); got != (tc.note != "") || !strings.Contains(notes, tc.note) {
				t.Errorf("notes = %q, want %q", notes, tc.note)
			}
			if n := w.count(routeDeployState); n != 1 {
				t.Errorf("deploy-state reads = %d, want 1 for the domains and the tags together", n)
			}
		})
	}
}
