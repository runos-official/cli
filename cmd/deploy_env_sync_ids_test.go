package cmd

import (
	"testing"

	"github.com/runos-official/cli/internal/deploy"
)

// TestMergeRequireIDs is the id rule of the dependency sync (finding
// 1848): runos deploy keeps an id the yaml names and fills a missing one;
// runos deploy sync writes the stored id over the yaml's.
func TestMergeRequireIDs(t *testing.T) {
	stored := []deploy.AppDependency{{Name: "db", Type: "postgresql", ID: "pg1"}, {Name: "cache", Type: "redis", ID: "rd1"}}
	cases := []struct {
		name   string
		yaml   map[string]deploy.ServiceRequirement
		policy requireIDPolicy
		want   map[string]string
	}{
		{"deploy keeps an explicit id", map[string]deploy.ServiceRequirement{"db": {Type: "postgresql", ID: "pg2"}}, keepYAMLIDs, map[string]string{"db": "pg2"}},
		{"deploy fills a missing id", map[string]deploy.ServiceRequirement{"db": {Type: "postgresql"}}, keepYAMLIDs, map[string]string{"db": "pg1"}},
		{"deploy leaves another type alone", map[string]deploy.ServiceRequirement{"db": {Type: "mysql"}}, keepYAMLIDs, map[string]string{"db": ""}},
		{"deploy sync refreshes an explicit id", map[string]deploy.ServiceRequirement{"db": {Type: "postgresql", ID: "pg2"}}, refreshYAMLIDs, map[string]string{"db": "pg1"}},
		{"deploy sync fills a missing id", map[string]deploy.ServiceRequirement{"db": {Type: "postgresql"}}, refreshYAMLIDs, map[string]string{"db": "pg1"}},
		{"an alias only on the server is not added", map[string]deploy.ServiceRequirement{"db": {Type: "postgresql"}}, refreshYAMLIDs, map[string]string{"db": "pg1"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mergeRequireIDs(tc.yaml, stored, tc.policy)
			if len(tc.yaml) != len(tc.want) {
				t.Errorf("requires = %v, want only %v", tc.yaml, tc.want)
			}
			for alias, id := range tc.want {
				if got := tc.yaml[alias].ID; got != id {
					t.Errorf("requires.%s.id = %q, want %q", alias, got, id)
				}
			}
		})
	}
	mergeRequireIDs(nil, stored, keepYAMLIDs) // a yaml with no requires block must not panic
}
