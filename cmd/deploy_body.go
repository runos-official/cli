package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/runos-official/cli/internal/apps"
	"github.com/runos-official/cli/internal/deploy"
	"github.com/runos-official/cli/internal/envfile"
)

// deployBody is what building the preparation body leaves for the rest
// of runos deploy.
type deployBody struct {
	preDeploySync         *syncResult
	envPaths              deploy.ResolvedEnvFiles
	requiresEnvCollisions []apps.ServerInjectedEnvCollision
	archiveRoot           string
}

// buildDeployBody completes deployConfig into the preparation body: the
// pre-deploy sync, the env files, their local refusals, the secret
// deletion guard, the archive root and Dockerfile checks, the secret
// file contents and the --build-arg list. A real deploy and a dry run
// both call it, so their bodies cannot differ; files holds the sync's
// writes, which reach the disk once the server accepts the deploy.
func buildDeployBody(files *deployLocalFiles, preDeploy *deployStatePhase, deployConfig *deploy.DeployConfig, configPath, cid string, buildArgsCli []deploy.BuildArgCliEntry) (*deployBody, error) {
	configDir := filepath.Dir(configPath)

	// Pre-deploy sync: pulls server-side env vars DOWN into files, which
	// holds them in memory until the server accepts the deploy (FCR 1164),
	// so the deploy body the CLI POSTs reflects whatever the console (or a
	// teammate) set since the last local refresh. Local-wins merge:
	//
	//   - Server-only keys: added to the local file. Captured in
	//     preDeploySync.{secret,env}LocalMissingServerHas so warnLocalDeletions
	//     can flag the case-E surprise at end of deploy: the user *deleted*
	//     a key locally and this pull silently re-added it, so the deploy
	//     also re-pushed it (deploy never deletes server keys; `runos apps
	//     sync` is the replace-all verb that does).
	//   - Same key, different value: local kept verbatim. The deploy that
	//     follows then pushes the local value, replacing the server's. This
	//     is the dominant path (every version bump) and is correctly
	//     silent — the user edited a value, deploy pushed it, no surprise
	//     to surface.
	//
	// Error return here is reserved for actual I/O failures (file write
	// errors); divergence between local and server is no longer an error.
	preDeploySync, syncErr := syncAppState(files, preDeploy, deployConfig, configPath, cid, keepYAMLIDs)
	if syncErr != nil {
		fmt.Fprintf(os.Stderr, "Warning: pre-deploy sync failed: %v\n", syncErr)
	}

	// Surface a one-line nudge for users still on the pre-multi-yaml env
	// layout (.runos.<cid>.env). The fallback that loaded that file
	// silently was removed when multi-yaml support landed because two
	// apps in the same cluster + directory would silently share env vars.
	deploy.WarnLegacyEnv(configDir, deployConfig, cid)

	// Load env vars from both env files AFTER sync so remote changes are
	// included. Two parallel sources:
	//  - secret env file (.runos.{cid}.{id}.env): sensitive, gitignored;
	//    populates customSecretEnvVars and lands in the K8s Secret.
	//  - plain env file (runos.{cid}.{id}.config.env): committed to VCS;
	//    populates customEnvVars and lands in the K8s ConfigMap.
	envPaths, envConfigChanged := files.resolveEnvFiles(configDir, deployConfig, cid)
	// Fail loud if the yaml explicitly names an env/secretEnv file that
	// doesn't exist. preDeploySync ran above, so a fresh checkout whose
	// file is reconstructable from server state already has it in files by
	// now; a path still missing here is an operator typo that would
	// otherwise ship EMPTY env (e.g. silently disabling an app's IP
	// allowlist). Auto-derived defaults stay exempt (placeholder written
	// post-deploy). Checked before SaveConfig so we don't persist on error.
	if err := files.verifyExplicitEnvFiles(envPaths); err != nil {
		return nil, err
	}
	if envConfigChanged {
		if err := files.saveConfig(configPath, deployConfig); err != nil {
			fmt.Fprintf(os.Stderr, "Warning: failed to update config with env paths: %v\n", err)
		}
	}
	customSecretEnvVars, err := files.loadEnv(envPaths.Secret)
	if err != nil {
		return nil, fmt.Errorf("failed to load secret env file: %w", err)
	}
	if err := envfile.Validate(customSecretEnvVars); err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Base(envPaths.Secret), err)
	}
	if customSecretEnvVars != nil {
		deployConfig.CustomSecretEnvVars = customSecretEnvVars
	}
	customEnvVars, err := files.loadEnv(envPaths.Plain)
	if err != nil {
		return nil, fmt.Errorf("failed to load env file: %w", err)
	}
	if err := envfile.Validate(customEnvVars); err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Base(envPaths.Plain), err)
	}
	if customEnvVars != nil {
		deployConfig.CustomEnvVars = customEnvVars
	}

	// Pre-flight conflict check. The conductor enforces this server-side
	// (and refuses the deploy with a 400), but failing fast on the client
	// keeps the error closer to the user's edit.
	if conflicts := envKeyConflicts(customSecretEnvVars, customEnvVars); len(conflicts) > 0 {
		return nil, fmt.Errorf(
			"env-var keys appear in both %s and %s: %s. "+
				"Move each key to exactly one file (typically secret values stay in the .env file, plain values move to the .config.env file).",
			filepath.Base(envPaths.Secret), filepath.Base(envPaths.Plain), strings.Join(conflicts, ", "),
		)
	}

	// Plain-side platform-claimed names: hard refusal. A `DATABASE_URL=...`
	// committed to VCS while the platform also injects one is silently
	// ignored at runtime (the requires-merge wins) and is the kind of
	// "looks right, totally wrong" trap that quietly persists in Git
	// history. The secret-side equivalent is harmless (apps_pull writes
	// it there and the merge re-runs on every deploy).
	if collisions := deployRequiresEnvCollisions(deployConfig, customEnvVars); len(collisions) > 0 {
		names := make([]string, 0, len(collisions))
		for _, c := range collisions {
			names = append(names, fmt.Sprintf("%s (claimed by requires.%s.env.%s)", c.EnvVar, c.Alias, c.Field))
		}
		return nil, fmt.Errorf(
			"plain env file %s contains platform-claimed names: %s. "+
				"These are injected by the platform from the linked service's credentials, "+
				"so a hand-authored value would be ignored at runtime and committed to VCS by mistake. "+
				"Remove them from %s (the platform-injected values land in the secret file %s automatically).",
			filepath.Base(envPaths.Plain), strings.Join(names, ", "),
			filepath.Base(envPaths.Plain), filepath.Base(envPaths.Secret),
		)
	}

	// Detect names in the local secret env file that the platform claims
	// via requires.<alias>.env (DATABASE_URL, REDIS_HOST, etc.). These
	// are NOT a problem on the secret side: apps_pull legitimately writes
	// them so the local file matches the K8s Secret, and they self-sync
	// across deploys. We track them here only to filter the post-deploy
	// "got merged back" warning below — for platform-claimed keys, the
	// re-merge is the design, not a deletion that didn't take effect.
	// (The plain-side equivalent — committing platform-claimed credentials
	// to VCS — is a real footgun, but conductor's secret/plain conflict
	// gate hard-refuses that on push so we don't need a CLI-side warning
	// for it.)
	requiresEnvCollisions := deployRequiresEnvCollisions(deployConfig, customSecretEnvVars)

	// Secret-deletion guard (story 489): the deploy body's secret map is
	// final here, and nothing destructive has run yet.
	if err := guardSecretDeletion(preDeploy, preDeploySync, deployConfig, filepath.Base(envPaths.Secret)); err != nil {
		return nil, err
	}

	// Resolve the build context now (cheap, just filepath.Join + os.Stat) so
	// we can show it in the confirm prompt. Defaults to the yaml's own
	// directory (configDir); when the yaml lives in a per-app subdirectory
	// and the source code is at the project root, the user sets
	// sourceDir: ".." so the tarball walks the right tree.
	archiveRoot, err := deploy.ResolveArchiveRoot(configDir, deployConfig.SourceDir)
	if err != nil {
		return nil, fmt.Errorf("invalid sourceDir: %w", err)
	}
	// I27-Y pre-flight: the dockerfile lives at <archiveRoot>/<dockerfile>
	// on the build server (BuildKit's --opt filename is relative to the
	// archive root). A misconfigured field (typo, or path relative to the
	// yaml's own dir instead of sourceDir) used to silently upload and
	// fail server-side with `failed to read dockerfile: open <name>: no
	// such file or directory`. Validate locally before any network call.
	dockerfileAbs, err := deploy.ResolveDockerfilePath(archiveRoot, deployConfig.Dockerfile)
	if err != nil {
		return nil, fmt.Errorf("invalid dockerfile: %w", err)
	}
	// I27-G: warn when the final stage runs upstream nginx as root, or as
	// non-root with the stock port-80 config. Non-blocking.
	if hint := deploy.NginxDockerfileHint(dockerfileAbs); hint != "" {
		fmt.Fprintln(os.Stderr, hint)
	}

	// Load secretFiles[].local file bytes (base64-encoded) into each
	// entry's Content field so PrepareDeployment's marshal carries the
	// conductor's expected wire shape `{filename, mountPath, content}`.
	// Conductor R2 wires the receive + orchestration end-to-end via the
	// new "Apply user secret files" step (update-only); without this
	// CLI-side load the wire body has only filename + mountPath and
	// the conductor's normalizeYaml treats the entries as malformed.
	// First-deploy users still need apps_secret-files_update because
	// the orchestration step is update-only. Regression target: I10-K
	// CLI half (wire-side flip).
	if err := deployConfig.LoadSecretFileContentsWith(files.readFileCapped, configDir); err != nil {
		return nil, fmt.Errorf("failed to load secret file contents: %w", err)
	}

	// Attach the parsed --build-arg list (validated earlier) to the
	// deploy config so PrepareDeployment marshals it into the request
	// body under `buildArgsCli`. The yaml's `buildArgs:` map ships in
	// the same body under `buildArgs`; conductor merges + applies
	// CLI > yaml precedence server-side. omitempty on BuildArgsCli
	// keeps argless deploys byte-equivalent to the pre-feature shape.
	if len(buildArgsCli) > 0 {
		deployConfig.BuildArgsCli = buildArgsCli
	}

	return &deployBody{
		preDeploySync:         preDeploySync,
		envPaths:              envPaths,
		requiresEnvCollisions: requiresEnvCollisions,
		archiveRoot:           archiveRoot,
	}, nil
}

// createDeployTarball builds the upload archive. It is a variable so a
// test can prove that a dry run or a refused deploy creates none.
var createDeployTarball = deploy.CreateTarball
