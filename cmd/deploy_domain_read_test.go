package cmd

import (
	"net/http"
	"strings"
	"testing"
)

// domainReadRefusal is how a deploy ends that could not read which custom
// domains it may remove.
const domainReadRefusal = "cannot read which custom domains the app has"

// deployKinds are the two ways to deploy with a runos.yaml. Each one sends
// the deploy on its own route.
var deployKinds = []struct {
	name, route string
	run         func(t *testing.T, w *stateWorld, yaml string, flags map[string]string) (string, error)
}{
	{"upload", routePrepare, func(t *testing.T, w *stateWorld, yaml string, flags map[string]string) (string, error) {
		run := runDeployInWorld(t, w, domainDriftHead+yaml, flags)
		return run.stderr, run.err
	}},
	{"commit", routeVCSDeploy, tryVCSYamlDeploy},
}

// FCR 4067: a failed read of the app's state skipped the question about the
// domains that go, so a short fault of the server let the deploy remove them.
func TestADeployThatCannotReadTheDomainsIsRefused(t *testing.T) {
	const named = "servicePortMappings:\n  - port: 3000\n    standardHttps: true\n    domains:\n      - fqdn: " + driftWeb + "\n  - port: 4000\n    standardHttps: true\n"
	is := func(status int) func(*stateWorld) { return func(w *stateWorld) { w.stateStatus = status } }
	noDomains := func(w *stateWorld) { w.appDomains = nil }
	noDomainsOlder := func(w *stateWorld) { w.appDomains, w.capabilities = nil, nil }
	oldServer := func(w *stateWorld) {
		w.stateStatus = http.StatusNotFound
		w.status[routeDomains] = http.StatusInternalServerError
	}

	for _, tc := range []struct {
		name  string
		yaml  string
		fault func(*stateWorld)
		goes  bool
		// driftFirst: this server does not say that it keeps the domains, so
		// they are drift, and an upload stops there already.
		driftFirst bool
	}{
		{"500, empty list", emptyAt3000, is(500), false, false},
		{"500, empty list for the whole app", silentPorts + "domain: []\n", is(500), false, false},
		{"500, a list of names", named, is(500), false, false},
		{"403, empty list", emptyAt3000, is(403), false, false},
		{"no connection, empty list", emptyAt3000, is(-1), false, false},
		{"an answer without domains, empty list", emptyAt3000, noDomains, false, false},
		{"an answer without domains, empty list for the whole app", silentPorts + "domain: []\n", noDomains, false, false},
		{"server without deploy-state, empty list", emptyAt3000, oldServer, false, true},
		// The answer that failed also says whether the server keeps them.
		{"500, no word about domains", silentPorts, is(500), false, false},
		{"an answer without domains, no word, server keeps them", silentPorts, noDomains, true, false},
		{"an answer without domains, no word, older server", silentPorts, noDomainsOlder, false, true},
	} {
		for _, kind := range deployKinds {
			for _, flag := range []string{"none", "yes", "force"} {
				t.Run(tc.name+"/"+kind.name+"/"+flag, func(t *testing.T) {
					w := domainDriftWorld(t, keepsOnUpload())
					tc.fault(w)
					flags := map[string]string{}
					if flag != "none" {
						flags[flag] = "true"
					}
					stderr, err := kind.run(t, w, tc.yaml, flags)
					sent := w.count(kind.route)

					if tc.goes || flag == "force" {
						if err != nil || sent != 1 {
							t.Fatalf("err = %v, deploys sent = %d, want one deploy\n%s", err, sent, stderr)
						}
						if warned := strings.Contains(stderr, "Warning: domain-removal gate skipped"); warned == tc.goes {
							t.Errorf("warning shown = %v, want %v\n%s", warned, !tc.goes, stderr)
						}
						return
					}
					want := domainReadRefusal
					if tc.driftFirst && kind.name == "upload" {
						want = "upstream drift detected"
					}
					if err == nil || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), "--force") {
						t.Errorf("err = %v, want %q and the flag that goes on\n%s", err, want, stderr)
					}
					if sent != 0 {
						t.Errorf("deploys sent = %d, want 0", sent)
					}
				})
			}
		}
	}
}

// A fault that passes costs a short wait: the read is tried again, and the
// deploy then names the domains that go, as on every other day.
func TestADeployReadsTheStateAgainAfterAShortFault(t *testing.T) {
	for _, kind := range deployKinds {
		t.Run(kind.name, func(t *testing.T) {
			w := domainDriftWorld(t, keepsOnUpload())
			w.stateFaults = 2
			answerYesTwiceInTerminal(t)
			stderr, err := kind.run(t, w, emptyAt3000, nil)
			if err != nil || w.count(kind.route) != 1 {
				t.Fatalf("err = %v, deploys sent = %d, want one deploy\n%s", err, w.count(kind.route), stderr)
			}
			if got := namedUnder(stderr, "WARNING: this deploy will REMOVE"); got != driftWeb {
				t.Errorf("named = %q, want %s\n%s", got, driftWeb, stderr)
			}
			if strings.Contains(stderr, "check failed") {
				t.Errorf("a gate was skipped although the read worked in the end\n%s", stderr)
			}
		})
	}
}

// Only a fault that can pass is tried again. A refusal is an answer.
func TestADeployTriesTheStateReadThreeTimesAtMost(t *testing.T) {
	for _, tc := range []struct {
		name          string
		status, reads int
	}{
		{"500", 500, 3}, {"503", 503, 3}, {"429", 429, 3}, {"no connection", -1, 3},
		{"401", 401, 1}, {"403", 403, 1}, {"404", 404, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := domainDriftWorld(t, keepsOnUpload())
			w.stateStatus = tc.status
			w.status[routeDomains] = 500
			if _, err := tryVCSYamlDeploy(t, w, emptyAt3000, map[string]string{"yes": "true"}); err == nil {
				t.Error("the deploy went on")
			}
			if n := w.count(routeDeployState); n != tc.reads {
				t.Errorf("deploy-state reads = %d, want %d", n, tc.reads)
			}
			if n := w.count(routeDomains); tc.status == 404 && n != 3 {
				t.Errorf("reads of the domain list of an older server = %d, want 3", n)
			}
		})
	}
}

// A server that does not answer costs one timeout, not three.
func TestADeployDoesNotTryAgainAfterALongWait(t *testing.T) {
	patience := stateReadPatience
	stateReadPatience = 0
	t.Cleanup(func() { stateReadPatience = patience })
	w := domainDriftWorld(t, keepsOnUpload())
	w.stateStatus = 500
	if _, err := tryVCSYamlDeploy(t, w, emptyAt3000, map[string]string{"yes": "true"}); err == nil {
		t.Error("the deploy went on")
	}
	if n := w.count(routeDeployState); n != 1 {
		t.Errorf("deploy-state reads = %d, want 1", n)
	}
}

// A server that keeps the domains for a commit only removes them on an upload.
func TestADeployAsksWhatTheServerKeepsForItsOwnKind(t *testing.T) {
	for _, kind := range deployKinds {
		t.Run(kind.name, func(t *testing.T) {
			w := domainDriftWorld(t, map[string]any{"domainsPreserved": true})
			w.appDomains = nil
			// The app and the yaml agree, so no drift stops the upload first.
			w.app["servicePortMappings"] = []any{map[string]any{"port": 3000, "standardHttps": true}}
			_, err := kind.run(t, w, "servicePortMappings:\n  - port: 3000\n    standardHttps: true\n", map[string]string{"yes": "true"})
			refused := err != nil && strings.Contains(err.Error(), domainReadRefusal)
			if want := kind.name == "upload"; refused != want {
				t.Errorf("refused = %v (%v), want %v", refused, err, want)
			}
		})
	}
}

// An app that was uploaded from this directory before stops earlier, at the
// check for newer uploads. That check prints nothing itself, so the command
// must print its error.
func TestADeployAfterAnUploadSaysWhyItStopsWhenTheReadFails(t *testing.T) {
	w := domainDriftWorld(t, keepsOnUpload())
	w.stateStatus = 500
	sidecar := map[string]string{".runos.k1." + worldAppID + ".source-version": "up-1\n"}
	run := runDeployInWorldWith(t, w, domainDriftHead+emptyAt3000, sidecar, map[string]string{"yes": "true"})
	if run.err == nil || !strings.Contains(run.err.Error(), "pre-deploy code drift check failed") || run.silenced {
		t.Errorf("err = %v, silenced = %v; want the reason, printed", run.err, run.silenced)
	}
	if strings.Contains(run.stderr, "Proceeding with deploy") {
		t.Errorf("stderr says that the deploy goes on\n%s", run.stderr)
	}
	if n := w.count(routePrepare); n != 0 {
		t.Errorf("deploys sent = %d, want 0", n)
	}
}
