package apps

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/runos-official/cli/internal/deploy"
)

// requiresSource is a server that holds one app and its links.
type requiresSource struct {
	DiffSource
	requires map[string]ServiceRequirement
}

func (s requiresSource) GetApp(string) (map[string]any, error) {
	return map[string]any{"id": "ab123", "name": "web", "deployType": "cli"}, nil
}
func (s requiresSource) GetAppEnvVars(string) (map[string]string, error)     { return nil, nil }
func (s requiresSource) ListSecretFiles(string) ([]SecretFileSummary, error) { return nil, nil }
func (s requiresSource) ListOverrides(string) ([]OverrideSummary, error)     { return nil, nil }
func (s requiresSource) ListCliArchives(string) ([]CliArchive, error)        { return nil, nil }
func (s requiresSource) ReadSecretEnv(string) (deploy.SecretEnvRead, error) {
	return deploy.SecretEnvRead{}, nil
}
func (s requiresSource) GetAppRequires(string) (map[string]ServiceRequirement, error) {
	return s.requires, nil
}

// An Umami link writes websiteId and websiteDomain into its own config. The
// user must not write them, so straight after a good deploy `apps diff` ended
// with 2 and the next `runos deploy` stopped at the drift gate.
var handlerKeyCases = []struct {
	name   string
	local  ServiceRequirement
	server ServiceRequirement
	drift  string // what the diff names, "" when there is none
}{
	{"keys that the yaml does not name",
		ServiceRequirement{Type: "umami", ID: "um1ab", Config: map[string]any{"domain": "a.example.com"}},
		ServiceRequirement{Type: "umami", ID: "um1ab", Config: map[string]any{"domain": "a.example.com", "websiteId": "w1", "websiteDomain": "a.example.com"}}, ""},
	{"no config in the yaml at all",
		ServiceRequirement{Type: "umami", ID: "um1ab"},
		ServiceRequirement{Type: "umami", ID: "um1ab", Config: map[string]any{"websiteId": "w1", "websiteDomain": "a.example.com"}}, ""},
	{"a key that the yaml names is compared",
		ServiceRequirement{Type: "umami", ID: "um1ab", Config: map[string]any{"websiteId": "w2"}},
		ServiceRequirement{Type: "umami", ID: "um1ab", Config: map[string]any{"websiteId": "w1", "websiteDomain": "a.example.com"}}, "websiteId"},
	{"another key of the server is drift",
		ServiceRequirement{Type: "umami", ID: "um1ab"},
		ServiceRequirement{Type: "umami", ID: "um1ab", Config: map[string]any{"websiteId": "w1", "domain": "b.example.com"}}, "domain"},
	{"the same key of another service type is drift",
		ServiceRequirement{Type: "postgresql", ID: "um1ab"},
		ServiceRequirement{Type: "postgresql", ID: "um1ab", Config: map[string]any{"websiteId": "w1"}}, "websiteId"},
	{"a link to another service is drift",
		ServiceRequirement{Type: "umami", ID: "um2cd"},
		ServiceRequirement{Type: "umami", ID: "um1ab", Config: map[string]any{"websiteId": "w1"}}, "um1ab"},
}

func TestDiffLeavesOutTheKeysThatTheLinkWrites(t *testing.T) {
	for _, tc := range handlerKeyCases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "runos.yaml")
			src := requiresSource{requires: map[string]ServiceRequirement{"analytics": tc.server}}
			// The file as `apps pull` writes it, with the link that the user has in it.
			raw, _ := src.GetApp("ab123")
			text, err := yaml.Marshal(BuildServerStateForDiff(raw, "k1", "acc", nil, nil, nil, nil, map[string]ServiceRequirement{"analytics": tc.local}))
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, text, 0o600); err != nil {
				t.Fatal(err)
			}
			local, err := LoadLocalApp(path)
			if err != nil {
				t.Fatal(err)
			}
			want := map[string]any{}
			for k, v := range tc.server.Config {
				want[k] = v
			}
			report, err := BuildDiffReport(src, local, path, "acc", "k1")
			if err != nil {
				t.Fatal(err)
			}
			got := report.YAML
			if tc.drift == "" && got.Status != StatusInSync {
				t.Errorf("status %s, want in_sync:\n%s", got.Status, got.UnifiedDiff)
			}
			if tc.drift != "" && (got.Status != StatusDrift || !strings.Contains(got.UnifiedDiff, tc.drift)) {
				t.Errorf("status %s, want drift that names %s:\n%s", got.Status, tc.drift, got.UnifiedDiff)
			}
			if !reflect.DeepEqual(src.requires["analytics"].Config, want) {
				t.Errorf("the diff changed the answer of the server: %v", src.requires["analytics"].Config)
			}
		})
	}
}

// Sync would send the whole yaml again and run each link again for nothing.
func TestSyncHasNothingToDoForTheKeysThatTheLinkWrites(t *testing.T) {
	server := map[string]ServiceRequirement{"analytics": {Type: "umami", ID: "um1ab", Config: map[string]any{"websiteId": "w1", "websiteDomain": "a.example.com"}}}
	local := &PulledApp{ID: "ab123", App: "web", DeployType: "cli", Requires: map[string]ServiceRequirement{"analytics": {Type: "umami", ID: "um1ab"}}}
	raw := map[string]any{"id": "ab123", "name": "web", "deployType": "cli"}
	if patch, diff, _, _ := computeYAMLPatch(local, raw, server); patch != nil || diff != "" {
		t.Errorf("sync sends a change:\n%s", diff)
	}
	local.Requires["analytics"] = ServiceRequirement{Type: "umami", ID: "um1ab", Config: map[string]any{"websiteId": "w2"}}
	patch, diff, _, _ := computeYAMLPatch(local, raw, server)
	if patch == nil || !strings.Contains(diff, "websiteId: w2") || strings.Contains(diff, "websiteDomain") {
		t.Errorf("a website that the yaml names must be a change, and only that:\n%s", diff)
	}
}
