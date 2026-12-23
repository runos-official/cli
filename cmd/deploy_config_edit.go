package cmd

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/runos-official/cli/internal/deploy"
	"gopkg.in/yaml.v3"
)

// watchedConfig is the runos.yaml of a running deploy. A deploy can wait
// at its question, for the server or for the build, and the user can save
// the file in that time (FCR 1164).
type watchedConfig struct {
	path string
	// known is what the deploy last read from the file or wrote to it.
	known diskContent
	// edited is true once the file held something else. Every later write
	// then only adds ids.
	edited bool
}

// watchConfig makes saveConfig keep an edit of the file at path from now on.
func (f *deployLocalFiles) watchConfig(path string) {
	f.config = &watchedConfig{path: path, known: readDiskContent(path)}
}

// configEdited reports whether the user changed the watched file. It warns
// the first time. A deleted file is not an edit: it is written again.
func (f *deployLocalFiles) configEdited() bool {
	w := f.config
	if w == nil || w.edited {
		return w != nil
	}
	if now := readDiskContent(w.path); !now.present || now == w.known {
		return false
	}
	w.edited = true
	fmt.Fprintf(os.Stderr, "Warning: %s changed while this deploy ran, so your version of the file stays. This deploy used the values from before that change, and adds only the ids that the file does not have. Run runos deploy again to send the new values.\n", filepath.Base(w.path))
	return true
}

// writeConfig writes c to the disk, or only its ids when the user changed
// the watched file.
func (f *deployLocalFiles) writeConfig(path string, c *deploy.DeployConfig) error {
	if f.config == nil || f.config.path != path {
		return deploy.SaveConfig(path, c)
	}
	if f.configEdited() {
		return addMissingIDs(path, c)
	}
	err := deploy.SaveConfig(path, c)
	f.config.known = readDiskContent(path)
	return err
}

// addMissingIDs puts the ids of c into the runos.yaml at path where it has
// none, and changes nothing else. Without the app id the next deploy makes
// a second app. A file that names another app stays as it is.
func addMissingIDs(path string, c *deploy.DeployConfig) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil || len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return fmt.Errorf("%s is not valid YAML now. Put `id: %s` into it before the next deploy, or that deploy makes a second app", filepath.Base(path), c.ID)
	}
	root := doc.Content[0]
	if id := yamlField(root, "id"); id != nil && id.Value != "" && id.Value != c.ID {
		return nil
	}
	changed := false
	for _, f := range [][2]string{{"deployType", c.DeployType}, {"id", c.ID}, {"cid", c.CID}, {"aid", c.AID}} {
		changed = fillYAMLField(root, f[0], f[1]) || changed
	}
	if requires := yamlField(root, "requires"); requires != nil {
		for alias, req := range c.Requires {
			entry := yamlField(requires, alias)
			if entry == nil || entry.Kind != yaml.MappingNode {
				continue
			}
			if kind := yamlField(entry, "type"); kind != nil && kind.Value == req.Type {
				changed = fillYAMLField(entry, "id", req.ID) || changed
			}
		}
	}
	if !changed {
		return nil
	}
	out, err := yaml.Marshal(&doc)
	if err != nil {
		return err
	}
	return os.WriteFile(path, out, 0o644)
}

// yamlField returns the value of key in the mapping m, or nil.
func yamlField(m *yaml.Node, key string) *yaml.Node {
	if m.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	return nil
}

// fillYAMLField sets key in the mapping m when m has no value for it, and
// reports whether it did.
func fillYAMLField(m *yaml.Node, key, value string) bool {
	old := yamlField(m, key)
	if value == "" || (old != nil && (old.Kind != yaml.ScalarNode || old.Value != "")) {
		return false
	}
	text := yaml.Node{}
	text.SetString(value)
	if old != nil {
		old.Tag, old.Value, old.Style = text.Tag, text.Value, text.Style
		return true
	}
	m.Content = append(m.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, &text)
	return true
}
