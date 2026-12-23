package deploy

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// FCR 3968: an empty domain list means "none", and a missing one means
// "not stated". The CLI used to drop the empty list on the wire and on
// the rewrite of runos.yaml, so the server read both as not stated.
func TestDomainListsKeepEmptyApartFromMissing(t *testing.T) {
	for _, tc := range []struct{ name, yaml, wire, file string }{
		{"empty list at a port", "servicePortMappings:\n  - port: 3000\n    domains: []\n", `"domains":[]`, "domains: []"},
		{"empty top-level list", "port: 3000\ndomain: []\n", `"domain":[]`, "domain: []"},
		{"no word about domains", "servicePortMappings:\n  - port: 3000\n", "", ""},
		{"keys without a value", "servicePortMappings:\n  - port: 3000\n    domains:\ndomain:\n", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := writeYAML(t, "app: a\n"+tc.yaml)
			cfg, err := LoadConfig(p)
			if err != nil {
				t.Fatal(err)
			}
			body, err := json.Marshal(cfg)
			if err != nil {
				t.Fatal(err)
			}
			if err := SaveConfig(p, cfg); err != nil {
				t.Fatal(err)
			}
			file, err := os.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			for what, c := range map[string][2]string{"request": {string(body), tc.wire}, "runos.yaml": {string(file), tc.file}} {
				got, want := c[0], c[1]
				if want == "" && strings.Contains(got, "domain") {
					t.Errorf("the %s must not state domains, got:\n%s", what, got)
				}
				if !strings.Contains(got, want) {
					t.Errorf("the %s must hold %s, got:\n%s", what, want, got)
				}
			}
		})
	}
}
