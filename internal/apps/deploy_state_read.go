package apps

import "github.com/runos-official/cli/internal/deploy"

// ReadSecretEnv runs deploy.ReadSecretEnv for this service's account and
// cluster. It goes through a deploy.Service because ReadSecretEnv tells
// a refusal from a failure by deploy.APIError, and the deploy-state
// client lives there.
func (s *Service) ReadSecretEnv(appID string) (deploy.SecretEnvRead, error) {
	return deploy.ReadSecretEnv(deploy.NewService(s.baseURL, s.token, s.cid, s.aid), appID)
}
