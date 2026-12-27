package cmd

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/deploy"
)

// FCR 3968: `runos deploy` of a VCS app names the custom domains that the
// deploy removes, before it asks for confirmation. A server that reports
// capabilities.domainsPreserved keeps the domains that runos.yaml says
// nothing about. A server without it removes them, or does not say, so
// the CLI warns.
func TestVCSDeployNamesTheDomainsItRemoves(t *testing.T) {
	const web, admin = "web.example.com", "admin.example.com"
	const ports = "servicePortMappings:\n  - port: 3000\n  - port: 4000\n"
	const emptyAt3000 = "servicePortMappings:\n  - port: 3000\n    domains: []\n  - port: 4000\n"
	keeps := map[string]any{"domainsPreserved": true}
	older := map[string]any{"decideOnly": true, "envPreserved": true}

	for _, tc := range []struct {
		name         string
		yaml         string
		capabilities map[string]any
		removes, may []string
	}{
		{"no word about domains, server keeps them", ports, keeps, nil, nil},
		{"port in short form, server keeps them", "port: 3000\n", keeps, nil, nil},
		{"empty list at one port, server keeps the other port", emptyAt3000, keeps, []string{web}, nil},
		{"a list, and a port that the yaml does not name", "servicePortMappings:\n  - port: 3000\n    domains:\n      - fqdn: " + web + "\n", keeps, []string{admin}, nil},
		{"top-level domain is the list of the whole app", "port: 3000\ndomain: " + web + "\n", keeps, []string{admin}, nil},
		{"empty top-level domain removes all", ports + "domain: []\n", keeps, []string{web, admin}, nil},
		{"every domain named", "port: 3000\ndomain:\n  - " + web + "\n  - " + admin + "\n", older, nil, nil},
		{"the same names in another spelling", "port: 3000\ndomain:\n  - Web.Example.com\n  - admin.example.com.\n", older, nil, nil},
		{"no word about domains, older server", ports, older, nil, []string{web, admin}},
		{"empty list at one port, older server", emptyAt3000, older, []string{web}, []string{admin}},
		{"no word about domains, server without capabilities", ports, nil, nil, []string{web, admin}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newStateWorld(t)
			w.capabilities = tc.capabilities
			w.refusePerReaders(http.StatusForbidden)
			w.appDomains = []map[string]any{{"fqdn": web, "port": 3000}, {"fqdn": admin, "port": 4000}}
			stderr, err := tryVCSYamlDeploy(t, w, tc.yaml, map[string]string{"yes": "true"})
			deploys := 1
			if tc.removes != nil { // each of these leaves a port without a domain
				deploys = 0
			}
			if (err == nil) != (deploys == 1) || w.count(routeVCSDeploy) != deploys {
				t.Errorf("err = %v, deploy requests = %d, want %d", err, w.count(routeVCSDeploy), deploys)
			}

			if got := namedUnder(stderr, "WARNING: this deploy will REMOVE"); got != strings.Join(tc.removes, " ") {
				t.Errorf("removed domains = %q, want %q\n%s", got, tc.removes, stderr)
			}
			if got := namedUnder(stderr, "WARNING: this deploy may REMOVE"); got != strings.Join(tc.may, " ") {
				t.Errorf("possibly removed domains = %q, want %q\n%s", got, tc.may, stderr)
			}
		})
	}
}

// A server from before deploy-state gives the names only, without a port.
func TestVCSDeployWarnsOnAServerWithoutDeployState(t *testing.T) {
	w := newStateWorld(t)
	w.stateStatus = http.StatusNotFound
	stderr := runVCSYamlDeploy(t, w, "port: 3000\n")
	if got := namedUnder(stderr, "WARNING: this deploy may REMOVE"); got != "old.example.com" {
		t.Errorf("possibly removed domains = %q, want old.example.com\n%s", got, stderr)
	}
}

// runVCSYamlDeploy runs `runos deploy --yes` on a VCS app whose runos.yaml
// ends with body, and returns stderr.
func runVCSYamlDeploy(t *testing.T, w *stateWorld, body string) string {
	t.Helper()
	stderr, err := tryVCSYamlDeploy(t, w, body, map[string]string{"yes": "true"})
	if err != nil {
		t.Fatalf("deploy failed: %v\n%s", err, stderr)
	}
	return stderr
}

// tryVCSYamlDeploy is runVCSYamlDeploy with the flags of the caller, for a
// deploy that may be refused.
func tryVCSYamlDeploy(t *testing.T, w *stateWorld, body string, flags map[string]string) (string, error) {
	t.Helper()
	w.app["deployType"] = "vcs"
	srv := w.serve()
	setupDeployTestEnv(t, srv.URL)
	path := filepath.Join(t.TempDir(), "runos.yaml")
	head := "app: demo\ndeployType: vcs\nid: " + worldAppID + "\ncid: k1\naid: acc1\nconfigPath: runos.yaml\n"
	if err := os.WriteFile(path, []byte(head+body), 0600); err != nil {
		t.Fatal(err)
	}
	c := newDeployTestCmd()
	all := map[string]string{"config": path, "sha": strings.Repeat("a", 40)}
	for k, v := range flags {
		all[k] = v
	}
	for k, v := range all {
		if err := c.Flags().Set(k, v); err != nil {
			t.Fatalf("set --%s: %v", k, err)
		}
	}
	var runErr error
	stderr := captureStderr(t, func() {
		captureStdout(t, func() { runErr = runDeploy(c, nil) })
	})
	return stderr, runErr
}

// namedUnder returns the names listed right after the line that starts
// with heading.
func namedUnder(stderr, heading string) string {
	_, after, found := strings.Cut(stderr, heading)
	if !found {
		return ""
	}
	var names []string
	for _, line := range strings.Split(after, "\n")[1:] {
		name, ok := strings.CutPrefix(line, "  - ")
		if !ok {
			break
		}
		names = append(names, name)
	}
	return strings.Join(names, " ")
}

// FCR 3972: on a server that reports capabilities.domainsPreservedOnUpload,
// a runos.yaml means the same for an upload as for a commit. An older server
// removes on an upload each domain that runos.yaml does not name, also when
// it reports domainsPreserved, which speaks of a commit only.
func TestUploadDeployNamesTheDomainsItRemoves(t *testing.T) {
	const web, admin = "web.example.com", "admin.example.com"
	ports := []deploy.ServicePortMapping{{Port: 3000}, {Port: 4000}}
	emptyAt3000 := []deploy.ServicePortMapping{{Port: 3000, Domains: deploy.DomainList{}}, {Port: 4000}}
	onUpload := map[string]any{"domainsPreserved": true, "domainsPreservedOnUpload": true}
	commitOnly := map[string]any{"domainsPreserved": true}

	for _, tc := range []struct {
		name         string
		ports        []deploy.ServicePortMapping
		capabilities map[string]any
		removes      []string
	}{
		{"no word about domains, server keeps them", ports, onUpload, nil},
		{"empty list at one port, server keeps the other port", emptyAt3000, onUpload, []string{web}},
		{"no word about domains, server keeps them for a commit only", ports, commitOnly, []string{web, admin}},
		{"empty list at one port, server keeps them for a commit only", emptyAt3000, commitOnly, []string{web, admin}},
		{"no word about domains, server without capabilities", ports, nil, []string{web, admin}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newStateWorld(t)
			w.capabilities = tc.capabilities
			w.appDomains = []map[string]any{{"fqdn": web, "port": 3000}, {"fqdn": admin, "port": 4000}}
			srv := w.serve()
			c := &deploy.DeployConfig{ID: worldAppID, ServicePortMappings: tc.ports}
			stderr := captureStderr(t, func() {
				if err := preDeployDomainRemovalGate(testStatePhase(deploy.NewService(srv.URL, "tok", "k1", "acc1"), srv.URL), c, false, false, true); (err != nil) != (tc.removes != nil) {
					t.Errorf("err = %v, want a stop only when a port loses its last domain", err)
				}
			})
			if got := namedUnder(stderr, "WARNING: this deploy will REMOVE"); got != strings.Join(tc.removes, " ") {
				t.Errorf("removed domains = %q, want %q\n%s", got, tc.removes, stderr)
			}
			if strings.Contains(stderr, "gate skipped") || strings.Contains(stderr, "may REMOVE") {
				t.Errorf("unexpected warning:\n%s", stderr)
			}
		})
	}
}
