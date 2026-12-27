package cmd

import (
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/apps"
	"github.com/runos-official/cli/internal/deploy"
)

const driftWeb, driftAdmin = "web.example.com", "admin.example.com"

// domainDriftWorld is an upload app with two ports and one custom domain at
// each, as after two domains were added in the Console. Nothing else is set,
// so only the domains can differ from domainDriftYAML.
func domainDriftWorld(t *testing.T, capabilities map[string]any) *stateWorld {
	w := newStateWorld(t)
	at := func(port int, fqdn string) map[string]any {
		return map[string]any{"port": port, "standardHttps": true,
			"domains": []any{map[string]any{"fqdn": fqdn, "enableCloudflareProxy": false}}}
	}
	w.app = map[string]any{
		"id": worldAppID, "osid": "app-" + worldAppID, "name": "demo", "deployType": "cli", "replicas": 1,
		"servicePortMappings": []any{at(3000, driftWeb), at(4000, driftAdmin)},
	}
	w.envVars, w.secretEnvVars = map[string]string{}, map[string]string{}
	w.secretKeys, w.injectedKeys = []string{}, []string{}
	w.secretFiles, w.overrides, w.dependencies = []map[string]any{}, []map[string]any{}, []map[string]any{}
	w.requires = map[string]any{}
	w.cliArchives = map[string]any{"cid": "k1", "appId": worldAppID, "appName": "demo", "archives": []any{}}
	w.appDomains = []map[string]any{{"fqdn": driftWeb, "port": 3000}, {"fqdn": driftAdmin, "port": 4000}}
	w.capabilities = capabilities
	return w
}

const (
	domainDriftHead = "app: demo\ndeployType: cli\nid: " + worldAppID + "\ncid: k1\naid: acc1\nreplicas: 1\n"
	silentPorts     = "servicePortMappings:\n  - port: 3000\n    standardHttps: true\n  - port: 4000\n    standardHttps: true\n"
	emptyAt3000     = "servicePortMappings:\n  - port: 3000\n    standardHttps: true\n    domains: []\n  - port: 4000\n    standardHttps: true\n"
)

// keepsOnUpload is a server that keeps the domains that runos.yaml says
// nothing about, also for an upload.
func keepsOnUpload() map[string]any {
	return map[string]any{"domainsPreserved": true, "domainsPreservedOnUpload": true}
}

// FCR 4036: the drift gate stopped a deploy because of domains that the
// server keeps, or that the domain gate asks about, so a person reached
// neither without --force. All other drift still stops the deploy.
func TestDomainsThatTheYamlDoesNotListAreNotDriftWhenTheServerKeepsThem(t *testing.T) {
	keeps := keepsOnUpload()
	commitOnly := map[string]any{"domainsPreserved": true}

	for _, tc := range []struct {
		name         string
		yaml         string
		capabilities map[string]any
		force, stops bool
		removes      string
	}{
		{name: "no word about domains", yaml: domainDriftHead + silentPorts, capabilities: keeps},
		{name: "empty list at one port", yaml: domainDriftHead + emptyAt3000, capabilities: keeps, removes: driftWeb},
		{name: "empty list for the whole app", yaml: domainDriftHead + silentPorts + "domain: []\n", capabilities: keeps, removes: driftWeb + " " + driftAdmin},
		{name: "no word about domains, --force", yaml: domainDriftHead + silentPorts, capabilities: keeps, force: true},
		{name: "empty list at one port, --force", yaml: domainDriftHead + emptyAt3000, capabilities: keeps, force: true, removes: driftWeb},

		{name: "every domain named", capabilities: keeps, yaml: domainDriftHead + "servicePortMappings:\n" +
			"  - port: 3000\n    standardHttps: true\n    domains:\n      - fqdn: " + driftWeb + "\n" +
			"  - port: 4000\n    standardHttps: true\n    domains:\n      - fqdn: " + driftAdmin + "\n"},
		{name: "a list without a domain of the server", capabilities: keeps, stops: true,
			yaml: domainDriftHead + strings.Replace(emptyAt3000, "domains: []", "domains:\n      - fqdn: other.example.com", 1)},
		{name: "a port that the yaml does not have", capabilities: keeps, stops: true,
			yaml: domainDriftHead + "servicePortMappings:\n  - port: 3000\n    standardHttps: true\n"},
		{name: "another field differs", yaml: strings.Replace(domainDriftHead, "replicas: 1", "replicas: 2", 1) + silentPorts, capabilities: keeps, stops: true},
		{name: "no word about domains, server keeps them for a commit only", yaml: domainDriftHead + silentPorts, capabilities: commitOnly, stops: true},
		{name: "empty list at one port, server keeps them for a commit only", yaml: domainDriftHead + emptyAt3000, capabilities: commitOnly, stops: true},
		{name: "no word about domains, server without capabilities", yaml: domainDriftHead + silentPorts, stops: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := domainDriftWorld(t, tc.capabilities)
			flags := map[string]string{"yes": "true"}
			if tc.force {
				flags["force"] = "true"
			}
			run := runDeployInWorld(t, w, tc.yaml, flags)

			if tc.stops {
				if run.err == nil || !strings.Contains(run.err.Error(), "drift") || w.count(routePrepare) != 0 {
					t.Fatalf("err = %v, %d deploy requests; want the drift gate to stop\n%s", run.err, w.count(routePrepare), run.stderr)
				}
				if !strings.Contains(run.stdout, driftAdmin) && strings.Contains(tc.name, "port that") {
					t.Errorf("the report does not show the domain of the port:\n%s", run.stdout)
				}
				return
			}
			if nobodyAsked := tc.removes != "" && !tc.force; nobodyAsked {
				if run.err == nil || !strings.Contains(run.err.Error(), "Nobody was asked") || w.count(routePrepare) != 0 {
					t.Fatalf("err = %v, %d deploy requests; want a stop, because --yes asks nobody", run.err, w.count(routePrepare))
				}
			} else if run.err != nil || w.count(routePrepare) != 1 {
				t.Fatalf("err = %v, %d deploy requests; want a deploy\n%s%s", run.err, w.count(routePrepare), run.stdout, run.stderr)
			}
			if got := namedUnder(run.stderr, "WARNING: this deploy will REMOVE"); got != tc.removes {
				t.Errorf("removed domains = %q, want %q\n%s", got, tc.removes, run.stderr)
			}
			if strings.Contains(run.stderr, "WILL be cleared") {
				t.Errorf("the drift part names domains that stay, or names them twice:\n%s", run.stderr)
			}
		})
	}
}

// After the deploy that removed the domain, the same yaml deploys again. It
// stops again for a real difference.
func TestAnEmptyDomainListIsNotDriftAfterTheRemoval(t *testing.T) {
	for _, tc := range []struct {
		head  string
		stops bool
	}{{domainDriftHead, false}, {strings.Replace(domainDriftHead, "replicas: 1", "replicas: 2", 1), true}} {
		w := domainDriftWorld(t, keepsOnUpload())
		delete(w.app["servicePortMappings"].([]any)[0].(map[string]any), "domains")
		w.appDomains = w.appDomains[1:]
		run := runDeployInWorld(t, w, tc.head+emptyAt3000, map[string]string{"yes": "true"})
		if stopped := run.err != nil && w.count(routePrepare) == 0; stopped != tc.stops {
			t.Errorf("err = %v, want stopped = %v\n%s", run.err, tc.stops, run.stdout)
		}
		if strings.Contains(run.stderr, "REMOVE") {
			t.Errorf("a removal warning without a domain to remove:\n%s", run.stderr)
		}
	}
}

// A server from before deploy-state reports no capabilities.
func TestDomainsStayDriftOnAServerWithoutDeployState(t *testing.T) {
	w := domainDriftWorld(t, keepsOnUpload())
	w.stateStatus = http.StatusNotFound
	run := runDeployInWorld(t, w, domainDriftHead+silentPorts, map[string]string{"yes": "true"})
	if run.err == nil || !strings.Contains(run.err.Error(), "drift") || w.count(routePrepare) != 0 {
		t.Errorf("err = %v, %d deploy requests; want the drift gate to stop", run.err, w.count(routePrepare))
	}
}

// pulledWithoutDomains is the yaml that the CLI writes for w's app, without its
// domains, and with an empty list at port 3000 when emptyList is set.
func pulledWithoutDomains(t *testing.T, w *stateWorld, emptyList bool) string {
	t.Helper()
	raw := map[string]any{"servicePortMappings": []any{
		map[string]any{"port": 3000, "standardHttps": true}, map[string]any{"port": 4000, "standardHttps": true},
	}}
	for k, v := range w.app {
		if k != "servicePortMappings" {
			raw[k] = v
		}
	}
	b, err := os.ReadFile(writePulledYaml(t, t.TempDir(), raw, "k1", "acc1"))
	if err != nil {
		t.Fatal(err)
	}
	if emptyList {
		return strings.Replace(string(b), "standardHttps: true\n", "standardHttps: true\n      domains: []\n", 1)
	}
	return string(b)
}

// runos apps diff must say the same as the deploy: domains that stay are a
// note and not drift. An empty list removes them, so that one stays drift.
func TestAppsDiffNamesTheDomainsThatStay(t *testing.T) {
	const note = "custom domains that stay, not in runos.yaml: "
	for _, tc := range []struct {
		name, deployType string
		emptyList        bool
		capabilities     map[string]any
		stateStatus      int
		drift            bool
		stays            string
	}{
		{name: "upload, server keeps them", capabilities: keepsOnUpload(), stays: driftWeb + " (port 3000), " + driftAdmin + " (port 4000)"},
		{name: "empty list at one port", emptyList: true, capabilities: keepsOnUpload(), drift: true, stays: driftAdmin + " (port 4000)"},
		{name: "upload, server keeps them for a commit only", capabilities: map[string]any{"domainsPreserved": true}, drift: true},
		{name: "commit, server keeps them for a commit only", deployType: "vcs", capabilities: map[string]any{"domainsPreserved": true}, stays: driftWeb + " (port 3000), " + driftAdmin + " (port 4000)"},
		{name: "server without deploy-state", capabilities: keepsOnUpload(), stateStatus: http.StatusNotFound, drift: true},
		{name: "credential that may not read deploy-state", capabilities: keepsOnUpload(), stateStatus: http.StatusForbidden, drift: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := domainDriftWorld(t, tc.capabilities)
			w.stateStatus = tc.stateStatus
			if tc.deployType != "" {
				w.app["deployType"] = tc.deployType
			}
			srv := w.serve()
			path := writeDeployFixture(t, pulledWithoutDomains(t, w, tc.emptyList))
			localApp, err := apps.LoadLocalApp(path)
			if err != nil {
				t.Fatal(err)
			}
			var report *apps.DiffReport
			stderr := captureStderr(t, func() {
				report, err = buildAppsDiff(apps.NewService(srv.URL, "tok", "k1", "acc1"), deploy.NewService(srv.URL, "tok", "k1", "acc1"), localApp, path)
			})
			if err != nil {
				t.Fatal(err)
			}
			if report.HasDrift() != tc.drift {
				t.Errorf("drift = %v, want %v\n%s", report.HasDrift(), tc.drift, report.YAML.UnifiedDiff)
			}
			if tc.emptyList && !strings.Contains(report.YAML.UnifiedDiff, driftWeb) {
				t.Errorf("the diff does not name the domain that the empty list removes\n%s", report.YAML.UnifiedDiff)
			}
			want := ""
			if tc.stays != "" {
				want = note + tc.stays + ". A deploy keeps them."
			}
			if got := strings.Join(report.Notes, "\n"); got != want {
				t.Errorf("notes = %q, want %q", got, want)
			}
			if refused := tc.stateStatus == http.StatusForbidden; strings.Contains(stderr, "could not read") != refused {
				t.Errorf("stderr = %q, want a reason only when the read is refused", stderr)
			}
		})
	}
}

// No domain is left out, so the server is not asked.
func TestAppsDiffAsksNothingWhenNoDomainIsLeftOut(t *testing.T) {
	w := domainDriftWorld(t, keepsOnUpload())
	w.app["servicePortMappings"] = []any{map[string]any{"port": 3000, "standardHttps": true}, map[string]any{"port": 4000, "standardHttps": true}}
	srv := w.serve()
	path := writeDeployFixture(t, pulledWithoutDomains(t, w, false))
	localApp, err := apps.LoadLocalApp(path)
	if err != nil {
		t.Fatal(err)
	}
	report, err := buildAppsDiff(apps.NewService(srv.URL, "tok", "k1", "acc1"), deploy.NewService(srv.URL, "tok", "k1", "acc1"), localApp, path)
	if err != nil || report.HasDrift() || w.count(routeDeployState) != 0 {
		t.Errorf("err = %v, drift = %v, %d deploy-state reads; want no drift and no read", err, report != nil && report.HasDrift(), w.count(routeDeployState))
	}
}
