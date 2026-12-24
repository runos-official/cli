package apps

import (
	"reflect"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// emptyValues gives for each field the value that means the same as no line.
// A line without a value (null) always does, and nil says that nothing else does.
type emptyValues map[string]any

// The CLI leaves out a line of runos.yaml whose value is false, 0 or empty. A
// person may write that line, and for the fields below it means the same as no
// line (FCR 4073). A new field of PulledApp with omitempty belongs here too,
// unless its empty value means something else to the server.
//
// Only the empty value of the field's own type counts: `healthCheck: false` is
// the text "false" for the server, and it refuses that.
//
// standardHttps is not here, because no line means true. 0 is not the same as no
// line for cpu and memory, because the CLI leaves them out when the resource
// class sets them, and for replicas, because 0 stops the app and no line keeps
// the number of the server.
// Top-level domain has a condition, see withoutExplicitDefaults.
var (
	noText = ""
	noList = []any{}
	noMap  = map[string]any{}

	emptyMeansAbsent = emptyValues{
		"secretEnv": noText, "env": noText, "sourceDir": noText, "dockerfile": noText, "configPath": noText,
		"clusterDomainId": noText, "resourceRequirementClassId": noText,
		"healthCheck": noText, "healthCheckPath": noText, "metricsPath": noText, "deploymentStrategy": noText,
		"healthCheckPort": nil, "metricsPort": nil, // the server refuses port 0
		"replicas": nil, "cpuRequestMc": nil, "cpuLimitMc": nil, "memoryRequestMb": nil, "memoryLimitMb": nil,
		"nodeAffinityTags": noList, "secretFiles": noList, "overrides": noList,
		"buildArgs": noMap, "requires": noMap, "integration": noMap,
	}
	emptyDomainMeansAbsent     = emptyValues{"domain": noList}
	emptyMeansAbsentInPort     = emptyValues{"domains": noList}
	emptyMeansAbsentInDomain   = emptyValues{"enableCloudflareProxy": false}
	emptyMeansAbsentInRequires = emptyValues{"id": noText, "class": noText, "config": noMap, "env": noMap}
	emptyMeansAbsentInOverride = emptyValues{"name": noText, "md5": noText}
	emptyMeansAbsentInFile     = emptyValues{"md5": noText}

	// An empty list of these removes everything on each deploy. No line keeps
	// what the server has by then, or stops the deploy. So a pull must not take
	// such a line out without asking, also when the server has none now.
	emptyListRemovesAll = []string{"domain", "domains", "nodeAffinityTags", "secretFiles"}
)

// explicitDefaults is a yaml without the lines that mean the same as no line.
type explicitDefaults struct {
	// text keeps a field that is not on a line of its own.
	text []byte
	// additiveOnly is SectionDiff.AdditiveOnly without all of these fields,
	// also the ones that stay in the text.
	additiveOnly bool
	// removeAll is SectionDiff.RemoveAllLists.
	removeAll []string
}

// withoutExplicitDefaults leaves the lines of local out that mean the same as
// no line, where server has none either.
func withoutExplicitDefaults(local, serverBytes []byte, server *PulledApp) explicitDefaults {
	var doc yaml.Node
	var parsed, serverMap map[string]any
	if yaml.Unmarshal(local, &doc) != nil || yaml.Unmarshal(local, &parsed) != nil ||
		yaml.Unmarshal(serverBytes, &serverMap) != nil || len(doc.Content) != 1 {
		return explicitDefaults{text: local, additiveOnly: yamlIsSubset(local, serverBytes)} // an empty file too
	}

	removeAll := emptyRemoveAllLists(parsed)
	d := defaultsDropper{}
	root := doc.Content[0]
	d.drop(root, parsed, serverMap, emptyMeansAbsent)
	// The server state has no top-level domain. An empty one removes the
	// domains of every port, so it is no line only when no port has one.
	if !slices.ContainsFunc(server.ServicePortMappings, func(p Port) bool { return len(p.Domains) > 0 }) {
		d.drop(root, parsed, serverMap, emptyDomainMeansAbsent)
	}
	eachItem(root, parsed, serverMap, "servicePortMappings", func(n *yaml.Node, l, s map[string]any) {
		d.drop(n, l, s, emptyMeansAbsentInPort)
		eachItem(n, l, s, "domains", func(n *yaml.Node, l, s map[string]any) {
			d.drop(n, l, s, emptyMeansAbsentInDomain)
		})
	})
	eachItem(root, parsed, serverMap, "requires", func(n *yaml.Node, l, s map[string]any) {
		d.drop(n, l, s, emptyMeansAbsentInRequires)
	})
	eachItem(root, parsed, serverMap, "overrides", func(n *yaml.Node, l, s map[string]any) {
		d.drop(n, l, s, emptyMeansAbsentInOverride)
	})
	eachItem(root, parsed, serverMap, "secretFiles", func(n *yaml.Node, l, s map[string]any) {
		d.drop(n, l, s, emptyMeansAbsentInFile)
	})
	out := explicitDefaults{text: local, additiveOnly: mapIsSubset(parsed, serverMap), removeAll: removeAll}
	if len(d) == 0 {
		return out
	}

	var kept strings.Builder
	for i, line := range strings.SplitAfter(string(local), "\n") {
		if !d[i+1] {
			kept.WriteString(line)
		}
	}
	// Another way to write yaml can put more on such a line than the field.
	var check map[string]any
	if yaml.Unmarshal([]byte(kept.String()), &check) == nil && reflect.DeepEqual(check, parsed) {
		out.text = []byte(kept.String())
	}
	return out
}

// emptyRemoveAllLists returns the names of emptyListRemovesAll that local gives as
// an empty list, for the app or at a port.
func emptyRemoveAllLists(local map[string]any) []string {
	places := []any{local}
	if ports, ok := local["servicePortMappings"].([]any); ok {
		places = append(places, ports...)
	}
	var names []string
	for _, name := range emptyListRemovesAll {
		if slices.ContainsFunc(places, func(place any) bool {
			fields, _ := place.(map[string]any)
			return reflect.DeepEqual(fields[name], noList)
		}) {
			names = append(names, name)
		}
	}
	return names
}

// defaultsDropper holds the numbers of the lines that go, from 1.
type defaultsDropper map[int]bool

// drop takes the fields that are empty in local, and that server does not have,
// out of local, and notes their lines.
func (d defaultsDropper) drop(node *yaml.Node, local, server map[string]any, fields emptyValues) {
	for name, empty := range fields {
		value, here := local[name]
		if _, there := server[name]; !here || there || !isEmptyValue(value, empty) {
			continue
		}
		delete(local, name)
		if key, _ := childOf(node, name); key != nil {
			d[key.Line] = true
		}
	}
}

// eachItem calls fn for each item of the list or the map under name that both
// sides have. The items of a list are compared by position, as mapIsSubset does.
func eachItem(node *yaml.Node, local, server map[string]any, name string, fn func(n *yaml.Node, l, s map[string]any)) {
	_, items := childOf(node, name)
	if items == nil {
		return
	}
	call := func(n *yaml.Node, l, s any) {
		lm, isMap := l.(map[string]any)
		sm, both := s.(map[string]any)
		if isMap && both {
			fn(n, lm, sm)
		}
	}
	switch l := local[name].(type) {
	case []any:
		s, _ := server[name].([]any)
		for i := 0; i < min(len(l), len(s), len(items.Content)); i++ {
			call(items.Content[i], l[i], s[i])
		}
	case map[string]any:
		s, _ := server[name].(map[string]any)
		for key := range l {
			_, item := childOf(items, key)
			call(item, l[key], s[key])
		}
	}
}

// childOf returns the key and the value of name in a yaml map, or nil.
func childOf(node *yaml.Node, name string) (key, value *yaml.Node) {
	if node == nil || node.Kind != yaml.MappingNode {
		return nil, nil
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == name {
			return node.Content[i], node.Content[i+1]
		}
	}
	return nil, nil
}

func isEmptyValue(v, empty any) bool {
	return v == nil || empty != nil && reflect.DeepEqual(v, empty)
}
