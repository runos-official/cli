package apps

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// plainServerApp is a server state in which only the required fields, one
// domain and one linked service are set. It has no resource class, so the CLI
// writes its four cpu and memory lines with 0.
func plainServerApp() *PulledApp {
	zero := func() *int { n := 0; return &n }
	return &PulledApp{
		App: "demo", DeployType: "cli", ID: "ab123", CID: "k1", AID: "acc1", Replicas: 1,
		CPURequestMc: zero(), CPULimitMc: zero(), MemoryRequestMb: zero(), MemoryLimitMb: zero(),
		ServicePortMappings: []Port{
			{Port: 3000, StandardHttps: BoolPtr(true), Domains: []MappingDomain{{Fqdn: "web.example.com"}}},
			{Port: 4000, StandardHttps: BoolPtr(true)},
		},
		Requires: map[string]ServiceRequirement{"db": {ID: "pg123", Type: "postgresql"}},
	}
}

// diffOfYAML compares text, as runos.yaml, with server.
func diffOfYAML(t *testing.T, text string, server *PulledApp) *DiffReport {
	t.Helper()
	path := filepath.Join(t.TempDir(), "runos.yaml")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	diff, err := ComputeYAMLDiff(path, server)
	if err != nil {
		t.Fatal(err)
	}
	return &DiffReport{YAML: diff}
}

func pulledText(t *testing.T, server *PulledApp) string {
	t.Helper()
	b, err := yaml.Marshal(server)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// withoutZeroResources is a yaml that a person wrote: it leaves out the cpu and
// memory lines that the CLI writes with 0.
func withoutZeroResources(text string) string {
	var out []string
	for _, line := range strings.Split(text, "\n") {
		if !strings.HasPrefix(line, "cpu") && !strings.HasPrefix(line, "memory") {
			out = append(out, line)
		}
	}
	return strings.Join(out, "\n")
}

// addLine puts line under the first line that is after, or at the end.
func addLine(t *testing.T, text, after, line string) string {
	t.Helper()
	if after == "" {
		return text + line + "\n"
	}
	if !strings.Contains(text, after+"\n") {
		t.Fatalf("no line %q in\n%s", after, text)
	}
	return strings.Replace(text, after+"\n", after+"\n"+line+"\n", 1)
}

// FCR 4073: the CLI leaves out a line that is false, 0 or empty. The same line
// written by hand was drift, and it stopped a deploy whose yaml also left out a
// line that the server has with 0.
func TestALineThatMeansTheSameAsNoLineIsNotDrift(t *testing.T) {
	const domain, port4000, service = "        - fqdn: web.example.com", "    - port: 4000", "        type: postgresql"
	noDomain := func(s *PulledApp) { s.ServicePortMappings[0].Domains = nil }
	noService := func(s *PulledApp) { s.Requires = nil }
	withFile := func(s *PulledApp) { s.SecretFiles = []SecretFile{{Filename: "a", MountPath: "/a", Local: "a"}} }
	withOverride := func(s *PulledApp) { s.Overrides = []Override{{ID: "ov1", Local: "a"}} }

	for _, tc := range []struct {
		line, after string
		server      func(*PulledApp)
	}{
		{line: "          enableCloudflareProxy: false", after: domain},
		{line: "          enableCloudflareProxy: null", after: domain},
		{line: "          enableCloudflareProxy: false # no proxy", after: domain},
		{line: "      domains: []", after: port4000},
		{line: "      domains:", after: port4000},
		{line: "domain: []", server: noDomain},
		{line: "nodeAffinityTags: []"},
		{line: "secretFiles: []"},
		{line: "overrides: []"},
		{line: "buildArgs: {}"},
		{line: "requires: {}", server: noService},
		{line: "        config: {}", after: service},
		{line: "        env: {}", after: service},
		{line: "        class: \"\"", after: service},
		{line: "healthCheck: \"\""},
		{line: "healthCheckPath: ''"},
		{line: "healthCheckPort:"},
		{line: "metricsPath: \"\""},
		{line: "metricsPort: null"},
		{line: "replicas:", server: func(s *PulledApp) { s.Replicas = 0 }},
		{line: "cpuLimitMc: null", server: func(s *PulledApp) { s.CPULimitMc = nil }},
		{line: "integration: {}"},
		{line: "clusterDomainId: \"\""},
		{line: "deploymentStrategy: \"\""},
		{line: "configPath: \"\""},
		{line: "sourceDir: \"\""},
		{line: "dockerfile: \"\""},
		{line: "secretEnv: \"\""},
		{line: "env: \"\""},
		{line: "resourceRequirementClassId: \"\""},
		{line: "      md5: \"\"", after: "      mountPath: /a", server: withFile},
		{line: "      name: \"\"", after: "    - id: ov1", server: withOverride},
	} {
		t.Run(strings.TrimSpace(tc.line), func(t *testing.T) {
			server := plainServerApp()
			if tc.server != nil {
				tc.server(server)
			}
			text := addLine(t, pulledText(t, server), tc.after, tc.line)
			if d := diffOfYAML(t, text, server).YAML; d.Status != StatusInSync {
				t.Errorf("status = %s, want in sync\n%s", d.Status, d.UnifiedDiff)
			}
			r := diffOfYAML(t, withoutZeroResources(text), server)
			if r.NeedsForceToDeploy() {
				t.Errorf("a yaml that also leaves out lines with 0 needs --force\n%s", r.YAML.UnifiedDiff)
			}
			if strings.Contains(r.YAML.UnifiedDiff, "-"+tc.line) {
				t.Errorf("the line is shown as a change\n%s", r.YAML.UnifiedDiff)
			}
		})
	}
}

// The line is not on a line of its own, so the text keeps it, and the deploy
// still goes on.
func TestAnExplicitDefaultInAnotherYamlStyleNeedsNoForce(t *testing.T) {
	server := plainServerApp()
	base := withoutZeroResources(pulledText(t, server))
	for name, text := range map[string]string{
		"first key of a list entry": strings.Replace(base, "- fqdn: web.example.com", "- enableCloudflareProxy: false\n          fqdn: web.example.com", 1),
		"in one line":               strings.Replace(base, "- fqdn: web.example.com", "- {fqdn: web.example.com, enableCloudflareProxy: false}", 1),
		"list over two lines":       base + "nodeAffinityTags: [\n  ]\n",
	} {
		if text == base {
			t.Fatalf("%s: the text did not change", name)
		}
		if r := diffOfYAML(t, text, server); r.NeedsForceToDeploy() {
			t.Errorf("%s: needs --force\n%s", name, r.YAML.UnifiedDiff)
		}
	}
}

// An empty value that changes something stays drift.
func TestAnEmptyValueThatChangesSomethingStaysDrift(t *testing.T) {
	const domain = "        - fqdn: web.example.com"
	named := func(s *PulledApp) {
		s.ResourceRequirementClassID, s.Replicas = "app.sl1.beff", 0
		s.CPURequestMc, s.CPULimitMc, s.MemoryRequestMb, s.MemoryLimitMb = nil, nil, nil, nil
	}
	port := 9090
	for _, tc := range []struct {
		name, old, line string
		server          func(*PulledApp)
	}{
		{"no cpu under a named class", "", "cpuRequestMc: 0", named},
		{"no memory limit under a named class", "", "memoryLimitMb: 0", named},
		{"no replicas under a named class", "", "replicas: 0", named},
		{"no replicas under custom", "", "replicas: 0", func(s *PulledApp) { s.ResourceRequirementClassID, s.Replicas = "custom", 0 }},
		{"health check port 0, which the server refuses", "", "healthCheckPort: 0", nil},
		{"metrics port 0, which the server refuses", "", "metricsPort: 0", nil},
		{"false in a text field", "", "healthCheck: false", nil},
		{"0 in a text field", "", "dockerfile: 0", nil},
		{"a text for a list", "", "nodeAffinityTags: \"\"", nil},
		{"one empty domain name", "", "domain: \"\"", func(s *PulledApp) { s.ServicePortMappings[0].Domains = nil }},
		{"no replicas, server has some", "replicas: 1", "replicas: 0", nil},
		{"standard https off", "standardHttps: true", "standardHttps: false", nil},
		{"proxy off, server has it on", "enableCloudflareProxy: true", "enableCloudflareProxy: false",
			func(s *PulledApp) { s.ServicePortMappings[0].Domains[0].EnableCloudflareProxy = true }},
		{"empty list for the whole app, server has a domain", "", "domain: []", nil},
		{"empty list at a port, server has a domain", "domains:\n" + domain, "domains: []", nil},
		{"empty path, server has one", "healthCheckPath: /up", "healthCheckPath: \"\"", func(s *PulledApp) { s.HealthCheckPath = "/up" }},
		{"port 0, server has one", "metricsPort: 9090", "metricsPort: 0", func(s *PulledApp) { s.MetricsPort = &port }},
		{"no tags, server has one", "nodeAffinityTags:\n    - gpu", "nodeAffinityTags: []", func(s *PulledApp) { s.NodeAffinityTags = []string{"gpu"} }},
		{"a field that the CLI does not know", "", "somethingElse: \"\"", nil},
		{"a value that is not empty", "", "healthCheckPort: 8080", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := plainServerApp()
			if tc.server != nil {
				tc.server(server)
			}
			pulled := pulledText(t, server)
			text := pulled + tc.line + "\n"
			if tc.old != "" {
				if text = strings.Replace(pulled, tc.old, tc.line, 1); text == pulled {
					t.Fatalf("no %q in\n%s", tc.old, pulled)
				}
			}
			d := diffOfYAML(t, text, server).YAML
			if d.Status != StatusDrift || !strings.Contains(d.UnifiedDiff, strings.TrimSpace(tc.line)) {
				t.Errorf("status = %s, want drift that shows %q\n%s", d.Status, tc.line, d.UnifiedDiff)
			}
			// A list that is shorter than the one of the server counts as a
			// difference that only the server has (valuesAdditive).
			if d.AdditiveOnly && !strings.HasSuffix(tc.line, "[]") {
				t.Errorf("the difference is taken for one that only the server has\n%s", d.UnifiedDiff)
			}
		})
	}
}

// An empty file has nothing that a pull would overwrite.
func TestAnEmptyYamlFileHasNothingToOverwrite(t *testing.T) {
	for _, text := range []string{"", "# only a comment\n"} {
		if d := diffOfYAML(t, text, plainServerApp()).YAML; d.Status != StatusDrift || !d.AdditiveOnly {
			t.Errorf("%q: status = %s, additive = %v, want drift that only the server has", text, d.Status, d.AdditiveOnly)
		}
	}
}

// secretFiles: [] keeps an app without secret files: a deploy removes one that
// somebody adds later. A file without the line does not, so a pull must ask
// before it takes the line out, although there is no difference now.
func TestAPullAsksBeforeItDropsAnEmptyListThatRemovesAll(t *testing.T) {
	const port4000 = "    - port: 4000"
	noDomain := func(s *PulledApp) { s.ServicePortMappings[0].Domains = nil }
	for _, tc := range []struct {
		line, after string
		server      func(*PulledApp)
		names       string
	}{
		{line: "secretFiles: []", names: "secretFiles"},
		{line: "secretFiles: [] # none", names: "secretFiles"},
		{line: "      domains: []", after: port4000, names: "domains"},
		{line: "domain: []\nsecretFiles: []", server: noDomain, names: "domain secretFiles"},
		{line: "secretFiles:"},
		{line: "      domains:", after: port4000},
		{line: "nodeAffinityTags: []", names: "nodeAffinityTags"},
		{line: "nodeAffinityTags:"},
		{line: "overrides: []"},
		{line: "healthCheck: \"\""},
	} {
		t.Run(strings.TrimSpace(tc.line), func(t *testing.T) {
			server := plainServerApp()
			if tc.server != nil {
				tc.server(server)
			}
			text := addLine(t, pulledText(t, server), tc.after, tc.line)
			for name, text := range map[string]string{"in sync": text, "server has more": withoutZeroResources(text)} {
				r := diffOfYAML(t, text, server)
				if got := strings.Join(r.YAML.RemoveAllLists, " "); got != tc.names || r.NeedsForceToOverwrite() != (tc.names != "") {
					t.Errorf("%s: lists = %q, pull needs --force = %v; want %q\n%s", name, got, r.NeedsForceToOverwrite(), tc.names, r.YAML.UnifiedDiff)
				}
				if r.NeedsForceToDeploy() {
					t.Errorf("%s: the deploy needs --force\n%s", name, r.YAML.UnifiedDiff)
				}
			}
		})
	}
}

// Somebody added an entry on the server, and the file still says that there must
// be none. A pull would write the entry over that line, so it asks (FCR 4107).
func TestAPullAsksBeforeItOverwritesAnEmptyListThatTheServerFilled(t *testing.T) {
	const port4000 = "    - port: 4000"
	noDomain := func(s *PulledApp) { s.ServicePortMappings[0].Domains = nil }
	domainAt4000 := func(s *PulledApp) { s.ServicePortMappings[1].Domains = []MappingDomain{{Fqdn: "api.example.com"}} }
	secretFile := func(s *PulledApp) { s.SecretFiles = []SecretFile{{Filename: "a", MountPath: "/a", Local: "a"}} }
	tag := func(s *PulledApp) { s.NodeAffinityTags = []string{"gpu"} }
	none := func(*PulledApp) {}

	for _, tc := range []struct {
		name, line, after string
		before, added     func(*PulledApp)
		names             string
	}{
		{"secret files", "secretFiles: []", "", none, secretFile, "secretFiles"},
		{"node tags", "nodeAffinityTags: []", "", none, tag, "nodeAffinityTags"},
		{"domains of a port", "      domains: []", port4000, none, domainAt4000, "domains"},
		{"domains of the app", "domain: []", "", noDomain, none, "domain"},
		{"two lists, one is filled", "secretFiles: []\nnodeAffinityTags: []", "", none, tag, "nodeAffinityTags secretFiles"},
		{"no line for secret files", "# nothing", "", none, secretFile, ""},
		{"no line for node tags", "# nothing", "", none, tag, ""},
		{"no line for domains", "# nothing", "", none, domainAt4000, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before, server := plainServerApp(), plainServerApp()
			tc.before(before)
			tc.added(server)
			r := diffOfYAML(t, addLine(t, pulledText(t, before), tc.after, tc.line), server)
			if got := strings.Join(r.YAML.RemoveAllLists, " "); got != tc.names || r.NeedsForceToOverwrite() != (tc.names != "") {
				t.Errorf("lists = %q, pull needs --force = %v; want %q\n%s", got, r.NeedsForceToOverwrite(), tc.names, r.YAML.UnifiedDiff)
			}
			if r.YAML.Status != StatusDrift {
				t.Errorf("status = %s, want drift", r.YAML.Status)
			}
		})
	}
}
