package cmd

import (
	"strings"
	"testing"
)

const (
	emptiedDomains = "without a custom domain"
	emptiedTags    = "without a node tag"
	noValue        = "has no value"
)

// A list in runos.yaml that says "none", or that has an entry without a value, can come from a
// template whose variable was empty. A deploy that then removes domains or node tags needs a
// person who says yes, or --force. In CI, and with --yes, it stops before it sends anything.
func TestADeployThatNobodyConfirmsRemovesNoDomainOrTagByAnEmptyList(t *testing.T) {
	port := func(domains string) string {
		return "servicePortMappings:\n  - port: 3000\n    standardHttps: true\n" + domains + "  - port: 4000\n    standardHttps: true\n"
	}
	tags := func(line string) string { return silentPorts + "nodeAffinityTags: " + line + "\n" }
	for _, tc := range []struct {
		name, yaml string
		removes    string // the domains or tags that go; "" is a deploy that removes nothing
		reason     string // of the stop; "" is a deploy that goes on with the warning
		commitOnly bool   // for an upload the drift gate stops first, as before
	}{
		{"port, []", port("    domains: []\n"), driftWeb, emptiedDomains, false},
		{"port, [ ]", port("    domains: [ ]\n"), driftWeb, emptiedDomains, false},
		{"app, []", silentPorts + "domain: []\n", driftWeb + " " + driftAdmin, emptiedDomains, false},
		{"tags, []", tags("[]"), "gpu disk:ssd", emptiedTags, false},
		{"tags, one entry left and one without a value", tags(`[gpu, ""]`), "disk:ssd", noValue, true},
		{"tags, a null entry", tags("[gpu, null]"), "disk:ssd", noValue, true},
		{"tags, a comma at the end", tags("[gpu, ]"), "disk:ssd", noValue, false},
		{"tags, a value that is missing", tags("[gpu, 'zone:']"), "disk:ssd", noValue, true},
		{"tags, a variable that nobody filled", tags("[gpu, '${ZONE}']"), "disk:ssd", noValue, true},
		{"tags, a list below, with an entry without a value", silentPorts + "nodeAffinityTags:\n  - gpu\n  -\n", "disk:ssd", noValue, true},
		{"tags, a shorter list", tags("[gpu]"), "disk:ssd", "", false},
		{"tags, a shorter list over lines", silentPorts + "nodeAffinityTags: [\n  gpu,\n]\n", "disk:ssd", "", false},
		{"tags, a line without a value", tags(""), "", "", false},
		{"port, a line without a value", port("    domains:\n"), "", "", false},
		{"app, an entry without a value", silentPorts + "domain: [" + driftWeb + ", \"\"]\n", driftAdmin, emptiedDomains, true},
		{"app, both names, one without its first part", "port: 3000\ndomain: [" + driftWeb + ", .example.com]\n", driftAdmin, emptiedDomains, true},
		{"port, a name without its first part", port("    domains:\n      - fqdn: .example.com\n"), driftWeb, noValue, true},
		{"port, another domain", port("    domains:\n      - fqdn: new.example.com\n"), driftWeb, "", true},
		{"a port that is gone", "servicePortMappings:\n  - port: 3000\n    standardHttps: true\n    domains:\n      - fqdn: " + driftWeb + "\n", driftAdmin, emptiedDomains, true},
	} {
		for _, kind := range deployKinds {
			for _, who := range []string{"CI", "CI --yes", "terminal --yes", "terminal y", "terminal n", "force"} {
				t.Run(tc.name+"/"+kind.name+"/"+who, func(t *testing.T) {
					w := nodeTagWorld(t)
					w.capabilities["nodeTagsPreserved"] = true
					flags := map[string]string{}
					switch who {
					case "CI --yes":
						flags["yes"] = "true"
					case "terminal --yes":
						answerInTerminal(t, "y")
						flags["yes"] = "true"
					case "terminal y":
						answerYesTwiceInTerminal(t)
					case "terminal n":
						answerInTerminal(t, "n")
					case "force":
						flags["force"] = "true"
					}
					stderr, err := kind.run(t, w, tc.yaml, flags)
					sent := w.count(kind.route)
					if tc.commitOnly && kind.name == "upload" && who != "force" {
						if err == nil || sent != 0 {
							t.Errorf("err = %v, deploys sent = %d; want the drift gate to stop", err, sent)
						}
						return
					}
					named := namedUnder(stderr, "WARNING: this deploy will REMOVE")
					if named != tc.removes {
						t.Errorf("named = %q, want %q\n%s", named, tc.removes, stderr)
					}
					asked := strings.HasPrefix(who, "terminal ") && who != "terminal --yes"
					if got := strings.Contains(stderr, "Proceed with removal?"); got != (asked && tc.removes != "") {
						t.Errorf("asked = %v\n%s", got, stderr)
					}
					if tc.reason != "" && !asked && who != "force" {
						if err == nil || sent != 0 {
							t.Fatalf("err = %v, deploys sent = %d; want a stop\n%s", err, sent, stderr)
						}
						for _, want := range append(strings.Fields(tc.removes), tc.reason, "nothing changed", "--force", "--yes does not") {
							if !strings.Contains(err.Error(), want) {
								t.Errorf("no %q in the reason: %v", want, err)
							}
						}
						return
					}
					if who == "terminal n" {
						if err == nil || sent != 0 {
							t.Errorf("err = %v, deploys sent = %d after the answer n", err, sent)
						}
						return
					}
					if err != nil || sent != 1 {
						t.Errorf("err = %v, deploys sent = %d; want one deploy\n%s", err, sent, stderr)
					}
				})
			}
		}
	}
}

// Nothing goes, so nothing stops: a list that says "none" on an app that has none.
func TestAnEmptyListOnAnAppThatHasNoneDeploys(t *testing.T) {
	for _, kind := range deployKinds {
		w := domainDriftWorld(t, keepsOnUpload())
		w.app["servicePortMappings"] = []any{map[string]any{"port": 3000, "standardHttps": true}, map[string]any{"port": 4000, "standardHttps": true}}
		w.appDomains = []map[string]any{}
		stderr, err := kind.run(t, w, emptyAt3000+"nodeAffinityTags: []\n", nil)
		if err != nil || w.count(kind.route) != 1 || strings.Contains(stderr, "REMOVE") {
			t.Errorf("%s: err = %v, deploys sent = %d\n%s", kind.name, err, w.count(kind.route), stderr)
		}
	}
}
