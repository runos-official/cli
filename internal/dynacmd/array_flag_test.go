package dynacmd

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/manifest"
	"github.com/spf13/cobra"
)

// listFields are the two shapes that the DNS commands have: a list of objects with text, and one with a list inside.
var listFields = []manifest.Field{
	{Name: "hosts", Type: "array", ItemType: "object", Description: "Every host record.", ItemFields: []manifest.Field{
		{Name: "name", Type: "string", Required: true}, {Name: "address", Type: "string", Required: true}, {Name: "note", Type: "string"}}},
	{Name: "zones", Type: "array", ItemType: "object", Description: "Every zone.", ItemFields: []manifest.Field{
		{Name: "domain", Type: "string", Required: true}, {Name: "upstreams", Type: "array", ItemType: "string", Required: true}}},
	{Name: "tags", Type: "array", ItemType: "string", Description: "Tags."},
	{Name: "names", Type: "array", Description: "Names."},
}

// FCR 964: the help listed a flag for a list of objects and never said how to write one.
func TestTheHelpOfAListOfObjectsShowsAWorkingValue(t *testing.T) {
	cmd := &cobra.Command{Use: "dns-apply"}
	addFieldFlags(cmd, listFields, "clusters/dns-apply")
	for name, example := range map[string]string{
		"hosts": `{"name":"...","address":"..."}`,
		"zones": `{"domain":"...","upstreams":["..."]}`,
	} {
		usage := cmd.Flags().Lookup(name).Usage
		if !strings.Contains(usage, "--"+name+" '"+example+"'") || !strings.Contains(usage, "'[]'") {
			t.Errorf("--%s: the help shows no value to copy: %q", name, usage)
		}
		var item map[string]any
		if err := json.Unmarshal([]byte(example), &item); err != nil {
			t.Errorf("--%s: the example is no JSON: %v", name, err)
		}
		if err := cmd.Flags().Set(name, example); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"tags", "names"} {
		if usage := cmd.Flags().Lookup(name).Usage; strings.Contains(usage, "JSON") {
			t.Errorf("--%s takes plain text, and its help says %q", name, usage)
		}
	}

	input, err := collectInput(cmd, nil, manifest.Command{Command: "clusters/dns-apply", Input: &manifest.Input{Fields: listFields}})
	if err != nil {
		t.Fatal(err)
	}
	hosts, _ := input["hosts"].([]any)
	if len(hosts) != 1 || hosts[0].(map[string]any)["address"] != "..." {
		t.Errorf("the value of the help did not become a list of objects: %v", input["hosts"])
	}
}

func TestTheRefusalOfAKeyValueNamesTheFieldsOfTheList(t *testing.T) {
	cmd := &cobra.Command{Use: "dns-apply"}
	addFieldFlags(cmd, listFields, "clusters/dns-apply")
	if err := cmd.Flags().Set("hosts", "app.example.test=192.0.2.10"); err != nil {
		t.Fatal(err)
	}
	_, err := collectInput(cmd, nil, manifest.Command{Command: "clusters/dns-apply", Input: &manifest.Input{Fields: listFields}})
	if err == nil || !strings.Contains(err.Error(), `--hosts '{"name":"...","address":"..."}'`) || strings.Contains(err.Error(), "port") {
		t.Errorf("err = %v, want the fields of a host record", err)
	}
}
