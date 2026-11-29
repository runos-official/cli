package apps

import "github.com/runos-official/cli/internal/deploy"

// CliArchiveLister lists an app's CLI archives. ComputeCodeVersionStatus
// reads the archive list through it.
type CliArchiveLister interface {
	ListCliArchives(appID string) ([]CliArchive, error)
}

// DiffSource is the server state BuildDiffReport compares the local
// yaml with. *Service reads it from the per-reader routes (runos apps
// diff). runos deploy reads it from one deploy-state answer instead
// (cmd/deploy_state_source.go). Both return the same types, so the
// report and its output do not depend on the source.
type DiffSource interface {
	CliArchiveLister
	GetApp(appID string) (map[string]any, error)
	GetAppEnvVars(appID string) (map[string]string, error)
	ListSecretFiles(appID string) ([]SecretFileSummary, error)
	ListOverrides(appID string) ([]OverrideSummary, error)
	GetAppRequires(appID string) (map[string]ServiceRequirement, error)
	ReadSecretEnv(appID string) (deploy.SecretEnvRead, error)
}
