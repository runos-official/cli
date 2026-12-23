package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/runos-official/cli/internal/deploy"
	"github.com/runos-official/cli/internal/envfile"
)

// deployLocalFiles is where runos deploy reads and writes the local env
// files and runos.yaml that build the preparation body. Until the server
// accepts the deploy every write stays in memory, as the bytes the disk
// would hold, and is read back from there, so a deploy that is refused, or
// that fails before it is accepted, leaves the directory as it found it
// (FCR 1164). writeHeld then writes them. A dry run never does. A held
// write that the disk would refuse is refused too.
type deployLocalFiles struct {
	// memory holds the files not yet written, by path; nil writes to the
	// disk at once.
	memory map[string][]byte
	// before holds what the disk had when an env file was first held, so
	// that writeHeld never writes over a later edit of the user.
	before map[string]diskContent
	// config is the runos.yaml of a deploy, or nil (deploy_config_edit.go).
	config *watchedConfig
}

// diskContent is what a path of the disk holds. An unreadable file is
// present with no data.
type diskContent struct {
	present bool
	data    string
}

func readDiskContent(path string) diskContent {
	data, err := os.ReadFile(path)
	return diskContent{present: !os.IsNotExist(err), data: string(data)}
}

// diskFiles reads and writes the disk (a sync after an accepted deploy,
// and runos deploy sync).
func diskFiles() *deployLocalFiles { return &deployLocalFiles{} }

// memoryFiles reads the disk and keeps every write in memory.
func memoryFiles() *deployLocalFiles {
	return &deployLocalFiles{memory: map[string][]byte{}, before: map[string]diskContent{}}
}

// writeHeld writes the held files to the disk, once the server accepted
// the deploy they belong to. A file that exists keeps its mode; a new one
// is an env file and is private. A failed write is a warning, because the
// deploy goes on. An env file that the user changed since it was read
// stays as it is: the deploy can wait at its question for a long time.
func (f *deployLocalFiles) writeHeld() {
	for path, data := range f.memory {
		if f.config != nil && f.config.path == path && f.configEdited() {
			continue // the next write says where the id belongs
		}
		if before, ok := f.before[path]; ok && readDiskContent(path) != before {
			fmt.Fprintf(os.Stderr, "Warning: %s changed while this deploy ran, so your version of the file stays. This deploy used the values from before that change. Run runos deploy again to send the new ones.\n", filepath.Base(path))
			continue
		}
		if err := os.WriteFile(path, data, 0o600); err != nil {
			fmt.Fprintf(os.Stderr, "Warning: failed to save %s: %v\n", filepath.Base(path), err)
		}
		if f.config != nil && f.config.path == path {
			f.config.known = readDiskContent(path)
		}
	}
	f.memory = nil
}

// exists is deploy.FileExists over this store.
func (f *deployLocalFiles) exists(path string) (bool, error) {
	if _, ok := f.memory[path]; ok {
		return true, nil
	}
	return deploy.DiskFileExists(path)
}

// readFileCapped is deploy.ReadFileCapped over this store.
func (f *deployLocalFiles) readFileCapped(path string, limit int64) ([]byte, error) {
	if data, ok := f.memory[path]; ok {
		if int64(len(data)) > limit {
			data = data[:limit]
		}
		return append([]byte(nil), data...), nil
	}
	return deploy.DiskReadFileCapped(path, limit)
}

// loadEnv reads an env file as deploy.LoadEnvFile does: nil, nil for an
// empty path or an absent file.
func (f *deployLocalFiles) loadEnv(path string) (map[string]string, error) {
	if data, ok := f.memory[path]; ok {
		return envfile.Parse(data), nil
	}
	return deploy.LoadEnvFile(path)
}

// saveEnv writes an env file.
func (f *deployLocalFiles) saveEnv(path string, vars map[string]string) error {
	if f.memory == nil {
		return deploy.SaveEnvFile(path, vars)
	}
	if path == "" {
		return fmt.Errorf("env file path is required")
	}
	if err := checkWritable(path); err != nil {
		return fmt.Errorf("failed to write %s: %w", filepath.Base(path), err)
	}
	if _, ok := f.before[path]; !ok {
		f.before[path] = readDiskContent(path)
	}
	f.memory[path] = envfile.Format(vars)
	return nil
}

// saveConfig writes runos.yaml.
func (f *deployLocalFiles) saveConfig(path string, c *deploy.DeployConfig) error {
	if f.memory == nil {
		return f.writeConfig(path, c)
	}
	data, err := deploy.MarshalConfig(c)
	if err != nil {
		return err
	}
	if err := checkWritable(path); err != nil {
		return fmt.Errorf("failed to write config: %w", err)
	}
	f.memory[path] = data
	return nil
}

// checkWritable refuses, without writing, a file write that the disk
// would refuse: a missing parent directory, a parent that is not a
// directory, a path that is a directory, or an existing file that may
// not be opened for writing. Opening an existing file without
// O_TRUNC changes neither its bytes nor its times.
func checkWritable(path string) error {
	parent, err := os.Stat(filepath.Dir(path))
	if err != nil {
		return err
	}
	if !parent.IsDir() {
		return fmt.Errorf("%s is not a directory", filepath.Dir(path))
	}
	info, err := os.Stat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.IsDir() {
		return fmt.Errorf("%s is a directory", path)
	}
	w, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	return w.Close()
}

// resolveEnvFiles is deploy.ResolveEnvFiles over this store.
func (f *deployLocalFiles) resolveEnvFiles(configDir string, c *deploy.DeployConfig, cid string) (deploy.ResolvedEnvFiles, bool) {
	return deploy.ResolveEnvFilesIn(f.exists, configDir, c, cid)
}

// verifyExplicitEnvFiles is deploy.VerifyExplicitEnvFiles over this store.
func (f *deployLocalFiles) verifyExplicitEnvFiles(paths deploy.ResolvedEnvFiles) error {
	return deploy.VerifyExplicitEnvFilesIn(f.exists, paths)
}

// mergeServerEnvIntoLocalFile reconciles one server-side env-var map with
// its corresponding local file. The merge is local-wins: server-only keys
// are pulled DOWN into the local file (so a teammate's console-set env
// shows up locally on the next deploy), but any key the local file already
// has — whether the value matches the server or not — is left untouched.
// The deploy that follows then pushes the local file up, which replaces
// the server-side env in full and resolves any divergence in the user's
// favour without us having to gate or warn.
//
// Returns the sorted list of keys the server has that the local file lacked
// at read time. Used by the caller's post-deploy `warnLocalDeletions` for
// the case-E hint: the user *deleted* a key locally, this pull silently
// re-added it, and the deploy then re-pushed it. Re-introducing a deleted
// key is the only genuinely surprising direction; deploy-time edits to
// existing keys (the dominant path — bumping a version, flipping a flag)
// are not surfaced because they're exactly what the user expected.
//
// Intentionally per-side because the secret/plain split runs the same
// logic against different files.
//
// Error return is reserved for I/O failures (file write errors). Mismatched
// local/server values are not errors and never abort the caller.
func (f *deployLocalFiles) mergeServerEnvIntoLocalFile(
	path string,
	serverVars map[string]string,
	_ string, // relPathForErrors: kept for caller signature stability; merge never errors on conflict now
	label string,
) ([]string, error) {
	localVars, err := f.loadEnv(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Warning: failed to read existing %s file: %v\n", label, err)
	}

	// Local-missing tracking: keys the merge below is about to re-introduce.
	// Only meaningful when the local file actually existed beforehand — a
	// first-time materialisation is a legitimate fresh pull, not a
	// deletion-that-got-reverted.
	var missing []string
	if ok, _ := f.exists(path); ok {
		for key := range serverVars {
			if _, present := localVars[key]; !present {
				missing = append(missing, key)
			}
		}
		sort.Strings(missing)
	}

	// Local-wins merge: copy local first so its values can never be
	// clobbered, then add only the server-only keys. This makes the
	// "same-key-different-value" case (the dominant path on every version
	// bump) a non-event: the local file is preserved verbatim and the
	// deploy that follows pushes those values up.
	merged := make(map[string]string, len(serverVars)+len(localVars))
	for k, v := range localVars {
		merged[k] = v
	}
	hasServerOnlyKeys := false
	for k, v := range serverVars {
		if _, exists := merged[k]; !exists {
			merged[k] = v
			hasServerOnlyKeys = true
		}
	}

	// Skip the file write only when local already has every server key,
	// i.e. the merge would be a strict no-op. We can't reuse `len(missing)`
	// here because that's intentionally empty when the local file doesn't
	// exist (defensive: first-time materialisation isn't a "user deleted
	// these"). Skipping in that case would leave the local file absent on
	// fresh-checkout deploys, the subsequent LoadEnvFile would return nil,
	// and customEnvVars would be omitted from the deploy body — which
	// conductor would interpret as "user wants empty ConfigMap" and wipe
	// the server's env on every deploy from a fresh clone.
	if !hasServerOnlyKeys {
		return missing, nil
	}

	if err := f.saveEnv(path, merged); err != nil {
		fmt.Fprintf(os.Stderr, "Warning: failed to save %s file: %v\n", label, err)
	}
	return missing, nil
}

// serverKeysMissingLocally returns the serverKeys the local env file at
// path does not hold. An absent or unreadable file holds no keys.
func (f *deployLocalFiles) serverKeysMissingLocally(path string, serverKeys []string) []string {
	local, _ := f.loadEnv(path)
	var missing []string
	for _, k := range serverKeys {
		if _, ok := local[k]; !ok {
			missing = append(missing, k)
		}
	}
	return missing
}
