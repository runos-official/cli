package deploy

import (
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// listsWithoutValue records which lists of runos.yaml have an entry without a value, as a
// template writes it when a variable is empty: "", null, a comma with nothing after it, a name
// with a part missing, or a variable that nobody filled. The decoded lists do not show all of
// these, because the decoder drops a null entry.
type listsWithoutValue struct{ domain, nodeTag bool }

// DomainWithoutValue reports whether a domain list, of the app or of a port, has an entry
// without a value.
func (c *DeployConfig) DomainWithoutValue() bool { return c.withoutValue.domain }

// NodeTagWithoutValue reports whether nodeAffinityTags has an entry without a value.
func (c *DeployConfig) NodeTagWithoutValue() bool { return c.withoutValue.nodeTag }

func (c *DeployConfig) findListsWithoutValue(data []byte) {
	var doc yaml.Node
	if yaml.Unmarshal(data, &doc) != nil || len(doc.Content) == 0 {
		return // the decoder has refused such a file
	}
	root := doc.Content[0]
	lines := strings.Split(string(data), "\n")
	hole := func(list *yaml.Node, incomplete func(string) bool, field string) bool {
		if list == nil || list.Tag == "!!null" {
			return false // no list, so the file says nothing
		}
		entries := []*yaml.Node{list}
		if list.Kind == yaml.SequenceNode {
			entries = list.Content
		}
		return endsInEmptyEntry(list, lines) || slices.ContainsFunc(entries, func(entry *yaml.Node) bool {
			if entry = followAlias(entry); entry.Kind == yaml.MappingNode {
				entry = yamlField(entry, field)
			}
			return entry == nil || entry.Tag == "!!null" || incomplete(strings.TrimSpace(entry.Value))
		})
	}
	c.withoutValue.nodeTag = hole(yamlField(root, "nodeAffinityTags"), incompleteTag, "")
	c.withoutValue.domain = hole(yamlField(root, "domain"), incompleteDomain, "")
	if ports := yamlField(root, "servicePortMappings"); ports != nil && ports.Kind == yaml.SequenceNode {
		for _, port := range ports.Content {
			if hole(yamlField(followAlias(port), "domains"), incompleteDomain, "fqdn") {
				c.withoutValue.domain = true
			}
		}
	}
}

func followAlias(n *yaml.Node) *yaml.Node {
	if n.Kind == yaml.AliasNode {
		return n.Alias
	}
	return n
}

// yamlField returns the value of a field of a mapping, or nil.
func yamlField(n *yaml.Node, name string) *yaml.Node {
	if n.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == name {
			return followAlias(n.Content[i+1])
		}
	}
	return nil
}

// incomplete reports a text that is empty, holds a variable that nobody filled, or is a list
// with an empty first or last part.
func incomplete(text string) bool {
	return text == "" || strings.ContainsAny(text, "${") || strings.HasPrefix(text, ",") || strings.HasSuffix(text, ",")
}

func incompleteTag(tag string) bool {
	return incomplete(tag) || strings.HasPrefix(tag, ":") || strings.HasSuffix(tag, ":")
}

func incompleteDomain(name string) bool {
	labels := strings.Split(strings.TrimSuffix(name, "."), ".")
	return incomplete(name) || len(labels) < 2 || slices.ContainsFunc(labels, func(label string) bool {
		return label == "" || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-")
	})
}

// endsInEmptyEntry reports a list in brackets whose last comma has nothing after it, as in
// [a, ]. A person writes a comma at the end too, when the bracket is on the next line.
func endsInEmptyEntry(list *yaml.Node, lines []string) bool {
	if list.Kind != yaml.SequenceNode || list.Style&yaml.FlowStyle == 0 || list.Line < 1 || list.Line > len(lines) {
		return false
	}
	first := []rune(lines[list.Line-1])
	text := append(first[min(max(list.Column-1, 0), len(first)):], []rune("\n"+strings.Join(lines[list.Line:], "\n"))...)
	depth, quote, comment := 0, rune(0), false
	afterComma, newlines, commented := false, 0, false
	for i, r := range text {
		switch {
		case comment:
			if r == '\n' {
				comment = false
				newlines++
			}
			continue
		case quote != 0:
			if r == quote && (quote == '\'' || text[i-1] != '\\') {
				quote = 0
			}
			continue
		case r == '\n':
			newlines++
			continue
		case r == ' ' || r == '\t' || r == '\r':
			continue
		case r == '#' && i > 0 && strings.ContainsRune(" \t\n", text[i-1]):
			comment, commented = true, true
			continue
		case (r == '\'' || r == '"') && strings.ContainsRune("[{,: \t\n", text[max(i-1, 0)]):
			quote = r
		case r == '[' || r == '{':
			depth++
		case r == ']' || r == '}':
			if depth--; depth == 0 {
				return afterComma && !commented && newlines != 1
			}
		}
		afterComma, newlines, commented = r == ',' && depth == 1, 0, false
	}
	return false
}
