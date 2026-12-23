package cmd

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"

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
// It updates the config and env file in place, through files (which holds
// the writes in memory before the deploy is accepted). Returns a result for
// summary printing.
// src is the deploy-state phase the reads come from (story 490). ids says
// how a stored dependency id meets a requires entry of the same alias and
// type (mergeRequireIDs).
func syncAppState(files *deployLocalFiles, src *deployStatePhase, deployConfig *deploy.DeployConfig, configPath, cid string, ids requireIDPolicy) (*syncResult, error) {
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
	envPaths, _ := files.resolveEnvFiles(configDir, deployConfig, cid)

	// Secret side: cmd/deploy_secret_sync.go.
	if err := syncSecretEnv(files, src, deployConfig, configDir, envPaths.Secret, cid, result); err != nil {
		return result, err
	}

	// Plain side. Same 404 suppression (I3-D).
	if envVars, err := src.plainEnvVars(deployConfig.ID); err != nil {
		if !isAPINotFound(err) {
			fmt.Fprintf(os.Stderr, "Warning: failed to fetch env vars: %v\n", err)
		}
	} else {
		result.envVars = envVars
		if envVars := withoutClaimedNames(envVars, deployConfig); len(envVars) > 0 {
			path := envPaths.Plain
			if path == "" {
				deployConfig.Env = deploy.DefaultEnvFilename(cid, deployConfig.ID)
				path = filepath.Join(configDir, deployConfig.Env)
			}
			missing, mergeErr := files.mergeServerEnvIntoLocalFile(path, envVars, deployConfig.Env, "env vars")
			if mergeErr != nil {
				return result, mergeErr
			}
			result.envLocalMissingServerHas = missing
		}
	}

	// Save config
	if err := files.saveConfig(configPath, deployConfig); err != nil {
		return result, fmt.Errorf("failed to save config: %w", err)
	}

	return result, nil
}

// withoutClaimedNames returns the server's plain env vars without the names
// that the app's requires entries inject. The platform owns such a name: a
// plain copy on the server is left over from before the entry, and in the
// user's file the claimed-names check would refuse it (FCR 1164).
func withoutClaimedNames(serverVars map[string]string, cfg *deploy.DeployConfig) map[string]string {
	kept := maps.Clone(serverVars)
	for _, c := range deployRequiresEnvCollisions(cfg, serverVars) {
		delete(kept, c.EnvVar)
	}
	return kept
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
