package deploy

import (
	"crypto/md5"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

// ReadFileCapped reads at most limit bytes of the file at path.
type ReadFileCapped func(path string, limit int64) ([]byte, error)

// DiskReadFileCapped is ReadFileCapped on the local disk.
func DiskReadFileCapped(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, limit))
}

// maxSecretFileBytes is the per-file size cap before base64 encoding.
// 100KiB is the conductor's hard limit on `apps_secret-files_update.add`
// entries; mirror it client-side so a too-large local file is caught
// here rather than via a server 400 after the marshal.
const maxSecretFileBytes = 100 * 1024

// LoadSecretFileContents reads each entry's `local` file path (resolved
// relative to configDir for relative paths), reads up to
// maxSecretFileBytes, base64-encodes the bytes, and writes the result
// to the entry's `Content` field. Called before PrepareDeployment
// marshals the config so the wire body carries `{filename, mountPath,
// content}` (the conductor's expected shape). Local + md5 stay
// suppressed from JSON.
//
// A nil receiver or empty SecretFiles slice is a no-op. Individual
// entries with an empty Local are skipped (no Content populated; the
// server will refuse the entry, but the rest of the deploy proceeds).
// Returns the first I/O error encountered; the caller bubbles it as
// "failed to load secret file" so the deploy aborts cleanly.
//
// Regression target: I10-K CLI half (the wire-side flip).
func (c *DeployConfig) LoadSecretFileContents(configDir string) error {
	return c.LoadSecretFileContentsWith(DiskReadFileCapped, configDir)
}

// LoadSecretFileContentsWith is LoadSecretFileContents with the file
// read given: runos deploy --dry-run passes one that also sees the files
// its in-memory sync wrote, so a secret file that is also an env file or
// runos.yaml carries the bytes a real deploy would send.
func (c *DeployConfig) LoadSecretFileContentsWith(read ReadFileCapped, configDir string) error {
	if c == nil || c.SecretFiles == nil || len(*c.SecretFiles) == 0 {
		return nil
	}
	files := *c.SecretFiles
	for i := range files {
		entry := &files[i]
		if entry.Local == "" {
			// No file path to read; leave Content empty so the server
			// sees the entry as malformed (per validateSecretFilesShape)
			// and refuses with a clear message rather than us guessing
			// here.
			continue
		}
		localPath := entry.Local
		if !filepath.IsAbs(localPath) {
			localPath = filepath.Join(configDir, localPath)
		}
		// Cap at maxSecretFileBytes+1 so we can detect overflow with a
		// single read without buffering the whole file in memory twice.
		data, err := read(localPath, maxSecretFileBytes+1)
		if err != nil {
			return fmt.Errorf("read secret file %q for entry %q: %w", entry.Local, entry.Filename, err)
		}
		if len(data) > maxSecretFileBytes {
			return fmt.Errorf("secret file %q exceeds the %d-byte cap (got at least %d bytes)", entry.Local, maxSecretFileBytes, len(data))
		}
		entry.Content = base64.StdEncoding.EncodeToString(data)
		// I10-Q: refresh the md5 sidecar so the local yaml mirrors the
		// just-pushed bytes. Without this, the yaml's `md5:` field keeps
		// whatever stale digest was written by the last `apps pull` (or
		// nothing on a first-deploy yaml authored by hand), and
		// `apps diff` reports spurious drift on the next read. Computed
		// from the raw bytes (not base64) so it matches the server-side
		// digest that conductor stores in the Secret annotation.
		digest := md5.Sum(data)
		entry.MD5 = hex.EncodeToString(digest[:])
	}
	return nil
}

// MarshalConfig returns the bytes SaveConfig writes for config.
func MarshalConfig(config *DeployConfig) ([]byte, error) {
	data, err := yaml.Marshal(config)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal config: %w", err)
	}
	return data, nil
}

// SaveConfig writes the config back to the file
func SaveConfig(path string, config *DeployConfig) error {
	data, err := MarshalConfig(config)
	if err != nil {
		return err
	}

	if err := os.WriteFile(path, data, 0644); err != nil {
		return fmt.Errorf("failed to write config: %w", err)
	}

	return nil
}
