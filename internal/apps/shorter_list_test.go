package apps

import (
	"os"
	"path/filepath"
	"testing"

	"gopkg.in/yaml.v3"
)

// serverWithLists is an app that has two entries in every list and map of
// runos.yaml. The second entry of each was added on the server after the pull.
func serverWithLists() *PulledApp {
	return &PulledApp{
		App: "demo", DeployType: "cli", ID: "ab123", CID: "k1", AID: "acc1",
		ResourceRequirementClassID: "app.sl1.beff",
		ServicePortMappings: []Port{
			{Port: 3000, StandardHttps: BoolPtr(true), Domains: []MappingDomain{{Fqdn: "a.example.com"}, {Fqdn: "b.example.com"}}},
			{Port: 4000, StandardHttps: BoolPtr(true)},
		},
		NodeAffinityTags: []string{"gpu", "ssd"},
		BuildArgs:        map[string]string{"A": "1", "B": "2"},
		SecretFiles:      []SecretFile{{Filename: "a", MountPath: "/a", Local: "a"}, {Filename: "b", MountPath: "/b", Local: "b"}},
		Overrides:        []Override{{ID: "ov1", Local: "a"}, {ID: "ov2", Local: "b"}},
		Requires:         map[string]ServiceRequirement{"db": {ID: "pg123", Type: "postgresql"}, "cache": {ID: "vk123", Type: "valkey"}},
	}
}

// An entry that somebody else added on the server stops the deploy when the
// list in runos.yaml does not have it. A shorter nodeAffinityTags list is not
// here: runos deploy names those tags and asks (FCR 4107).
func TestAShorterListInTheYamlStopsTheDeploy(t *testing.T) {
	for name, shorten := range map[string]func(*PulledApp){
		"nodeAffinityTags, no line":     func(p *PulledApp) { p.NodeAffinityTags = nil },
		"servicePortMappings":           func(p *PulledApp) { p.ServicePortMappings = p.ServicePortMappings[:1] },
		"domains of a port":             func(p *PulledApp) { p.ServicePortMappings[0].Domains = p.ServicePortMappings[0].Domains[:1] },
		"secretFiles":                   func(p *PulledApp) { p.SecretFiles = p.SecretFiles[:1] },
		"overrides":                     func(p *PulledApp) { p.Overrides = p.Overrides[:1] },
		"buildArgs":                     func(p *PulledApp) { delete(p.BuildArgs, "B") },
		"requires":                      func(p *PulledApp) { delete(p.Requires, "cache") },
		"nothing (the same lists pass)": func(*PulledApp) {},
	} {
		t.Run(name, func(t *testing.T) {
			local := serverWithLists()
			shorten(local)
			text, err := yaml.Marshal(local)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(t.TempDir(), "runos.yaml")
			if err := os.WriteFile(path, text, 0o600); err != nil {
				t.Fatal(err)
			}
			diff, err := ComputeYAMLDiff(path, serverWithLists())
			if err != nil {
				t.Fatal(err)
			}
			if stops, want := (&DiffReport{YAML: diff}).NeedsForceToDeploy(), name != "nothing (the same lists pass)"; stops != want {
				t.Errorf("stops = %v, want %v\n%s", stops, want, diff.UnifiedDiff)
			}
		})
	}
}
