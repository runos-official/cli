package cmd

import (
	"cmp"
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
	// edited is true once the file held something else. The deploy then
	// never writes the file again.
	edited bool
	// advice is what the user was last told about the app id.
	advice string
}

// watchConfig makes saveConfig keep an edit of the file at path from now
// on. Call it before the deploy reads the file, so that no edit is missed.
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
	fmt.Fprintf(os.Stderr, "Warning: %s changed while this deploy ran, so your version of the file stays as it is. This deploy used the values from before that change.\n", filepath.Base(w.path))
	return true
}

// writeConfig writes c to the disk. A watched file that the user changed
// stays as it is, and the user is told where the app id belongs.
func (f *deployLocalFiles) writeConfig(path string, c *deploy.DeployConfig) error {
	if f.config == nil || f.config.path != path {
		return deploy.SaveConfig(path, c)
	}
	if f.configEdited() {
		f.config.adviseID(c)
		return nil
	}
	err := deploy.SaveConfig(path, c)
	f.config.known = readDiskContent(path)
	return err
}

// adviseID tells the user, once per answer, where the id of the deployed
// app c belongs. The CLI never puts it into the changed file itself: that
// file can be for another app now, and the next deploy would then send the
// content of that app as an update of this one.
func (w *watchedConfig) adviseID(c *deploy.DeployConfig) {
	advice := idAdvice(filepath.Base(w.path), []byte(readDiskContent(w.path).data), c)
	if advice != w.advice {
		w.advice = advice
		fmt.Fprintln(os.Stderr, advice)
	}
}

// idAdvice compares raw, the content of the changed file name, with the
// deployed app c.
func idAdvice(name string, raw []byte, c *deploy.DeployConfig) string {
	deployed := fmt.Sprintf("This deploy was for the app %q in the cluster %s, and its id is %s.", c.App, c.CID, c.ID)
	var now struct{ App, ID, CID, AID string }
	if err := yaml.Unmarshal(raw, &now); err != nil {
		return fmt.Sprintf("%s The file %s is not valid now. Put `id: %s` into the file of that app before you deploy it again.", deployed, name, c.ID)
	}
	differs := func(inFile, inDeploy string) bool { return inFile != "" && inFile != inDeploy }
	// The id decides when the file has one: an app can get a new name.
	other := differs(now.ID, c.ID) || now.ID == "" && differs(now.App, c.App)
	switch {
	case other || differs(now.CID, c.CID) || differs(now.AID, c.AID):
		return fmt.Sprintf("%s The file %s is for another app, cluster or account now (app %q, cluster %q), so do not put this id into it. The line `id: %s` belongs in the file of the app %q.",
			deployed, name, now.App, cmp.Or(now.CID, "not set"), c.ID, c.App)
	case now.ID == "":
		return fmt.Sprintf("%s The file %s has no id. Put `id: %s` into it, then run runos deploy again to send the new values. Without the id, the next deploy does not know this app.", deployed, name, c.ID)
	default:
		return "Run runos deploy again to send the new values."
	}
}
