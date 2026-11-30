package deploy

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/runos-official/cli/internal/envfile"
)

// FileExists reports whether a file exists. An error other than "does
// not exist" is returned as the error.
type FileExists func(path string) (bool, error)

// DiskFileExists is FileExists on the local disk.
func DiskFileExists(path string) (bool, error) {
	_, err := os.Stat(path)
	if err == nil {
		return true, nil
	}
	if os.IsNotExist(err) {
		return false, nil
	}
	return false, err
}

// ResolvedEnvFiles holds the resolved absolute paths of the two env-var
// files an app deploy may pull from. Either path may be empty when the
// config has no `id` yet (first deploy of a new app), in which case the
// CLI deploy proceeds with no env vars from that source.
type ResolvedEnvFiles struct {
	Secret string
	Plain  string

	// SecretExplicit / PlainExplicit record whether the resolved path is a
	// genuinely operator-authored, custom reference (true) or the canonical
	// cid+id default (false). False covers both an absent field AND a field
	// whose value equals the auto-derived default — because the CLI writes
	// that default back into the yaml on first deploy, so on later deploys
	// it is indistinguishable from (and must be treated identically to) a
	// fresh auto-derive. The distinction drives VerifyExplicitEnvFiles: a
	// custom reference that points at a missing file is an operator mistake
	// and must fail loud (otherwise the deploy silently ships EMPTY env, e.g.
	// disabling an app's in-app IP allowlist); a canonical default may
	// legitimately be absent (no secret vars; plain placeholder is written
	// post-deploy) and stays exempt.
	SecretExplicit bool
	PlainExplicit  bool
}

// ResolveEnvFiles determines both env-file paths based on config state.
//
// Priority for each side:
//  1. Explicit `secretEnv` / `env` field in runos.yaml, used as-is.
//  2. Default filenames keyed off `cid` + `id`:
//     - secret: `.runos.{cid}.{id}.env` (gitignored by default)
//     - plain:  `runos.{cid}.{id}.config.env` (committed to VCS)
//
// Returns the resolved absolute paths and whether the config was modified
// (needs saving). The config is mutated to record the auto-derived
// filenames so subsequent deploys round-trip cleanly. The secret default
// is recorded only when its file exists (FCR 170).
//
// The cluster-scoped legacy form (.runos.{cid}.env, no app id) used to be
// a third fallback for the secret side, but it's app-agnostic: two apps
// in the same cluster sharing one directory would silently pick up each
// other's env vars. Removed when multi-yaml support landed.
// WarnLegacyEnv surfaces the rename hint for any user still on that
// layout.
func ResolveEnvFiles(configDir string, config *DeployConfig, cid string) (ResolvedEnvFiles, bool) {
	return ResolveEnvFilesIn(DiskFileExists, configDir, config, cid)
}

// ResolveEnvFilesIn is ResolveEnvFiles with the existence check given:
// runos deploy --dry-run passes one that also sees the files its
// in-memory sync wrote, so it resolves what a real deploy resolves.
func ResolveEnvFilesIn(exists FileExists, configDir string, config *DeployConfig, cid string) (ResolvedEnvFiles, bool) {
	var paths ResolvedEnvFiles
	modified := false

	// Secret side (sensitive, gitignored).
	if config.SecretEnv != "" {
		paths.Secret = filepath.Join(configDir, config.SecretEnv)
		// A configured value equal to the canonical auto-derived default is
		// the CLI's OWN write-back from a prior deploy (round-trip), not an
		// operator-authored reference. The default secret file is
		// legitimately absent when the app has no secret vars, so it must
		// stay exempt from VerifyExplicitEnvFiles — otherwise the second
		// deploy fails on a file the CLI itself referenced but never created.
		// A genuinely custom name keeps Explicit=true and the fail-loud
		// protection (bug 102 / aef934f).
		paths.SecretExplicit = config.ID == "" || config.SecretEnv != DefaultSecretEnvFilename(cid, config.ID)
	} else if config.ID != "" {
		filename := DefaultSecretEnvFilename(cid, config.ID)
		paths.Secret = filepath.Join(configDir, filename)
		// Record the reference only once the file exists (FCR 170). The
		// default secret file is absent when the app has no secret vars,
		// and a yaml that names an absent file misleads every reader.
		// Deploy never writes a placeholder here, unlike the plain side.
		if ok, err := exists(paths.Secret); ok && err == nil {
			config.SecretEnv = filename
			modified = true
		}
	}

	// Plain side (committed, no leading dot). Same canonical-default-is-not-
	// explicit rule as the secret side above.
	if config.Env != "" {
		paths.Plain = filepath.Join(configDir, config.Env)
		paths.PlainExplicit = config.ID == "" || config.Env != DefaultEnvFilename(cid, config.ID)
	} else if config.ID != "" {
		filename := DefaultEnvFilename(cid, config.ID)
		config.Env = filename
		paths.Plain = filepath.Join(configDir, filename)
		modified = true
	}

	return paths, modified
}

// ErrMissingExplicitEnvFile signals that a path the yaml explicitly named
// via `env:` / `secretEnv:` does not exist on disk. Callers wrap it with
// the field and path; detect it with errors.Is.
var ErrMissingExplicitEnvFile = errors.New("referenced env file does not exist")

// VerifyExplicitEnvFiles fails loud when an explicitly-referenced env or
// secret-env file is missing. An `env:` / `secretEnv:` field that names a
// non-existent file is an operator mistake (typo, wrong relative path):
// loading it silently as empty would deploy the app with EMPTY env vars,
// e.g. wiping out ALLOWED_CIDRS and disabling the app's in-app source-IP
// allowlist with no error. Auto-derived defaults are exempt — they're
// legitimately absent on first deploy (a placeholder is written
// post-deploy via writeDeployIaCArtifacts). Mirrors the fail-loud
// treatment LoadSecretFileContents / LoadLocalOverrides already give
// missing explicit references. Call it after ResolveEnvFiles, once any
// pre-deploy server-state sync has had its chance to materialise the file.
func VerifyExplicitEnvFiles(paths ResolvedEnvFiles) error {
	return VerifyExplicitEnvFilesIn(DiskFileExists, paths)
}

// VerifyExplicitEnvFilesIn is VerifyExplicitEnvFiles with the existence
// check given, for the same reason as ResolveEnvFilesIn.
func VerifyExplicitEnvFilesIn(exists FileExists, paths ResolvedEnvFiles) error {
	if err := requireEnvFileExists(exists, "env:", paths.Plain, paths.PlainExplicit); err != nil {
		return err
	}
	return requireEnvFileExists(exists, "secretEnv:", paths.Secret, paths.SecretExplicit)
}

// requireEnvFileExists errors when an explicitly-referenced env file is
// absent. Non-explicit (auto-derived) paths and empty paths are no-ops.
func requireEnvFileExists(exists FileExists, field, path string, explicit bool) error {
	if !explicit || path == "" {
		return nil
	}
	ok, err := exists(path)
	if err != nil {
		return fmt.Errorf("stat %s %q: %w", field, path, err)
	}
	if !ok {
		return fmt.Errorf("%s %q (referenced in runos.yaml): %w (create it, or drop the %s field if the app needs no env vars from that source)", field, path, ErrMissingExplicitEnvFile, field)
	}
	return nil
}

// LoadEnvFile reads an env file at the given path and returns key-value
// pairs. Returns nil, nil if the path is empty or the file does not
// exist. Uses the lossless dotenv parser in internal/envfile so values
// with newlines, leading/trailing whitespace, or quote characters
// round-trip cleanly. Issue 73.
func LoadEnvFile(path string) (map[string]string, error) {
	if path == "" {
		return nil, nil
	}

	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to read %s: %w", filepath.Base(path), err)
	}

	return envfile.Parse(data), nil
}

// SaveEnvFile writes env vars to the given path using the lossless
// dotenv format from internal/envfile.
func SaveEnvFile(path string, envVars map[string]string) error {
	if path == "" {
		return fmt.Errorf("env file path is required")
	}

	if err := os.WriteFile(path, envfile.Format(envVars), 0600); err != nil {
		return fmt.Errorf("failed to write %s: %w", filepath.Base(path), err)
	}

	return nil
}
