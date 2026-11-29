package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/runos-official/cli/internal/deploy"
)

// syncResult holds what changed during a sync operation
type syncResult struct {
	deps          []deploy.AppDependency
	secretEnvVars map[string]string
	envVars       map[string]string
	// secretLocalMissingServerHas / envLocalMissingServerHas are the lists of
	// env-var names the server has stored that the local file did NOT have
	// at the moment syncAppState read it. The merge step re-introduces
	// these into the local file (deploy's env handling is additive), so a
	// user who deleted them from the file and re-deployed will silently
	// see the values come back. Surfaced to the caller so a post-deploy
	// warning can tell the user to use `runos apps sync` (replace-all) for
	// actual deletions.
	secretLocalMissingServerHas []string
	envLocalMissingServerHas    []string
	// secretRead and secretReadErr are the outcome of the secret read
	// (deploy.ReadSecretEnv). secretReadDone is false when the sync made
	// no secret read. The pre-deploy secret guard reuses them.
	secretRead     deploy.SecretEnvRead
	secretReadErr  error
	secretReadDone bool
}

// syncAppState syncs dependencies and env vars from the deployed app state.
// It updates the config and env file in place. Returns a result for summary printing.
// src is the deploy-state phase the reads come from (story 490). ids says
// how a stored dependency id meets a requires entry of the same alias and
// type (mergeRequireIDs).
func syncAppState(src *deployStatePhase, deployConfig *deploy.DeployConfig, configPath, cid string, ids requireIDPolicy) (*syncResult, error) {
	if deployConfig.ID == "" {
		return nil, nil
	}

	configDir := filepath.Dir(configPath)
	result := &syncResult{}

	// Fetch and sync dependencies. 404 is the first-deploy ordering case
	// (the AppDocument hasn't been minted yet); the upcoming
	// PrepareDeployment will create it, so the empty result is correct
	// and the warning was just noise (I3-D).
	deps, err := src.dependencies(deployConfig.ID)
	if err != nil {
		if !isAPINotFound(err) {
			// Finding 1447: same fail-open shape as the other
			// preflight-read warnings, so it gets the same hint.
			fmt.Fprintf(os.Stderr, "Warning: failed to fetch dependencies: %v\n", err)
		}
	} else {
		result.deps = deps
		mergeRequireIDs(deployConfig.Requires, deps, ids)
	}

	// Fetch and sync env vars from both sources. Each side merges
	// independently with its corresponding local file so the merge is
	// surgical: a key in the secret Secret stays in .runos.{cid}.{id}.env
	// and a key in the plain ConfigMap stays in
	// runos.{cid}.{id}.config.env.
	envPaths, _ := deploy.ResolveEnvFiles(configDir, deployConfig, cid)

	// Secret side: cmd/deploy_secret_sync.go.
	if err := syncSecretEnv(src, deployConfig, configDir, envPaths.Secret, cid, result); err != nil {
		return result, err
	}

	// Plain side. Same 404 suppression (I3-D).
	if envVars, err := src.plainEnvVars(deployConfig.ID); err != nil {
		if !isAPINotFound(err) {
			fmt.Fprintf(os.Stderr, "Warning: failed to fetch env vars: %v\n", err)
		}
	} else {
		result.envVars = envVars
		if len(envVars) > 0 {
			path := envPaths.Plain
			if path == "" {
				deployConfig.Env = deploy.DefaultEnvFilename(cid, deployConfig.ID)
				path = filepath.Join(configDir, deployConfig.Env)
			}
			missing, mergeErr := mergeServerEnvIntoLocalFile(path, envVars, deployConfig.Env, "env vars")
			if mergeErr != nil {
				return result, mergeErr
			}
			result.envLocalMissingServerHas = missing
		}
	}

	// Save config
	if err := deploy.SaveConfig(configPath, deployConfig); err != nil {
		return result, fmt.Errorf("failed to save config: %w", err)
	}

	return result, nil
}

// requireIDPolicy says what a stored dependency id does to a requires
// entry of the same alias and type.
type requireIDPolicy int

const (
	// keepYAMLIDs fills only an entry with no id. runos deploy uses it in
	// both of its syncs: runos.yaml is the source of truth for requires
	// (FPL646 ruling S5), so an id the yaml names reaches the preparation
	// and Conductor decides the link change (finding 1848).
	keepYAMLIDs requireIDPolicy = iota
	// refreshYAMLIDs writes every stored id over the yaml's. runos deploy
	// sync uses it: that command exists to pull the deployed ids down.
	refreshYAMLIDs
)

// mergeRequireIDs copies stored dependency ids into requires entries of
// the same alias and type, under policy.
func mergeRequireIDs(requires map[string]deploy.ServiceRequirement, deps []deploy.AppDependency, policy requireIDPolicy) {
	for _, dep := range deps {
		req, ok := requires[dep.Name]
		if !ok || req.Type != dep.Type {
			continue
		}
		if req.ID != "" && policy == keepYAMLIDs {
			continue
		}
		req.ID = dep.ID
		requires[dep.Name] = req
	}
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
func mergeServerEnvIntoLocalFile(
	path string,
	serverVars map[string]string,
	_ string, // relPathForErrors: kept for caller signature stability; merge never errors on conflict now
	label string,
) ([]string, error) {
	localVars, err := deploy.LoadEnvFile(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Warning: failed to read existing %s file: %v\n", label, err)
	}

	// Local-missing tracking: keys the merge below is about to re-introduce.
	// Only meaningful when the local file actually existed beforehand — a
	// first-time materialisation is a legitimate fresh pull, not a
	// deletion-that-got-reverted.
	var missing []string
	if _, statErr := os.Stat(path); statErr == nil {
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

	if err := deploy.SaveEnvFile(path, merged); err != nil {
		fmt.Fprintf(os.Stderr, "Warning: failed to save %s file: %v\n", label, err)
	}
	return missing, nil
}

// warnLocalDeletions prints the post-deploy "got merged back" hint for one
// env-file side. `path` is the file the user edits, `missing` is the list
// of keys present on the server but absent from the local file at the
// moment the pre-deploy merge ran. `requiresFiltered` (optional) filters
// out keys already surfaced by the requires-env-shadowing warning so we
// don't double-warn for the same key with two different framings.
func warnLocalDeletions(path string, missing []string, requiresFiltered map[string]bool) {
	if path == "" || len(missing) == 0 {
		return
	}
	var filtered []string
	for _, k := range missing {
		if requiresFiltered != nil && requiresFiltered[k] {
			continue
		}
		filtered = append(filtered, k)
	}
	if len(filtered) == 0 {
		return
	}
	fmt.Fprintln(os.Stderr)
	fmt.Fprintf(os.Stderr,
		"Warning: %d env key(s) on the server were missing from %s and got merged back into the local file:\n",
		len(filtered), path)
	for _, k := range filtered {
		fmt.Fprintf(os.Stderr, "  %s\n", k)
	}
	fmt.Fprintf(os.Stderr, "\n`runos deploy` is additive: it pulls server env vars down into local but never pushes deletions up.\n")
	fmt.Fprintf(os.Stderr, "If you intended to remove these from the server, run `runos apps sync` (NOT another deploy);\n")
	fmt.Fprintf(os.Stderr, "the replace-all env-vars push is the only way the CLI deletes server-side env vars.\n")
}
