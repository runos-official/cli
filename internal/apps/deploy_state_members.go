package apps

import (
	"encoding/json"
	"fmt"

	"github.com/runos-official/cli/internal/deploy"
)

// The functions below decode one contract D member of a deploy-state
// answer into the type the per-reader route's method returns. Each uses
// that method's decoder, because the member is the route's inner value.
// An absent or null member is an error (deploy.DeployState.Member).

// StateApp decodes the app member as GetApp decodes GET /apps/:id.
func StateApp(st *deploy.DeployState) (map[string]any, error) {
	raw, err := st.Member("app")
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("failed to parse deploy-state app: %w", err)
	}
	return out, nil
}

// StateEnvVars decodes the envVars member as GetAppEnvVars does.
func StateEnvVars(st *deploy.DeployState) (map[string]string, error) {
	raw, err := st.Member("envVars")
	if err != nil {
		return nil, err
	}
	return parseEnvVarsResponse(raw)
}

// StateSecretFiles decodes the secretFiles member, the inner `files`
// list of GET .../secret-files.
func StateSecretFiles(st *deploy.DeployState) ([]SecretFileSummary, error) {
	raw, err := st.Member("secretFiles")
	if err != nil {
		return nil, err
	}
	var out []SecretFileSummary
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("failed to parse deploy-state secretFiles: %w", err)
	}
	return out, nil
}

// StateOverrides decodes the overrides member as ListOverrides does.
func StateOverrides(st *deploy.DeployState) ([]OverrideSummary, error) {
	raw, err := st.Member("overrides")
	if err != nil {
		return nil, err
	}
	var out []OverrideSummary
	if err := unmarshalListResponse(raw, "overrides", &out); err != nil {
		return nil, fmt.Errorf("failed to list overrides: %w", err)
	}
	return out, nil
}

// StateRequires decodes the requires member as GetAppRequires does.
func StateRequires(st *deploy.DeployState) (map[string]ServiceRequirement, error) {
	raw, err := st.Member("requires")
	if err != nil {
		return nil, err
	}
	out := map[string]ServiceRequirement{}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("failed to parse deploy-state requires: %w", err)
	}
	return out, nil
}

// StateCliArchives decodes the cliArchives member as ListCliArchives
// does.
func StateCliArchives(st *deploy.DeployState) ([]CliArchive, error) {
	raw, err := st.Member("cliArchives")
	if err != nil {
		return nil, err
	}
	var env cliArchivesEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, fmt.Errorf("failed to parse deploy-state cliArchives: %w", err)
	}
	return env.Archives, nil
}
