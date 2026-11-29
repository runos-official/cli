package cmd

import (
	"fmt"
	"strings"

	"github.com/runos-official/cli/internal/deploy"
)

// guardSecretDeletion refuses a CLI-upload deploy that could delete
// secret env vars the credential cannot read back (story 489, objective
// finding 341). It runs before the preparation request, in every mode,
// and no flag overrides it.
//
// The server applies the secret set that the deploy body carries. A
// credential that may read values merges the server's keys into the
// body first (syncAppState), so nothing is lost. A names-only credential
// cannot, so a body that lacks a user-set server key would delete it,
// unless the server reports capabilities.envPreserved.
//
// It reuses the pre-deploy sync's read when there was one, and reads
// otherwise (declared scoped mode skips the sync). secretFile names the
// local secret file in the refusal.
func guardSecretDeletion(svc *deploy.Service, preDeploySync *syncResult, deployConfig *deploy.DeployConfig, secretFile string) error {
	if deployConfig.ID == "" {
		return nil
	}
	var read deploy.SecretEnvRead
	var readErr error
	if preDeploySync != nil && preDeploySync.secretReadDone {
		read, readErr = preDeploySync.secretRead, preDeploySync.secretReadErr
	} else {
		read, readErr = deploy.ReadSecretEnv(svc, deployConfig.ID)
	}
	refuse, keys, reason := secretDeletionRisk(read, readErr, deployConfig.CustomSecretEnvVars)
	if !refuse {
		return nil
	}
	if len(keys) > 0 {
		return fmt.Errorf("refusing to deploy: %s. Secret keys this deploy would remove: %s. Add them to %s, or deploy with a credential that may read secret values", reason, strings.Join(keys, ", "), secretFile)
	}
	return fmt.Errorf("refusing to deploy: %s", reason)
}

// secretDeletionRisk is the guard's decision. bodyKeys is the secret map
// the deploy body carries. keys lists (names only) the user-set server
// keys the body lacks, when that is the reason.
//
// A 404 on the value read means the app has no stored secrets yet (the
// first-deploy case), so there is nothing to delete. Every other read
// error refuses: an error never means "no secrets on the server".
func secretDeletionRisk(read deploy.SecretEnvRead, readErr error, bodyKeys map[string]string) (refuse bool, keys []string, reason string) {
	if readErr != nil {
		if isAPINotFound(readErr) {
			return false, nil, ""
		}
		return true, nil, fmt.Sprintf("the CLI could not read the app's secret env vars (%v), so it cannot tell whether this deploy would remove some. Run the deploy again when the server answers", readErr)
	}
	switch read.Mode {
	case deploy.SecretEnvValues:
		return false, nil, ""
	case deploy.SecretEnvNamesUnavailable:
		return true, nil, "this credential may not read secret values, and this server does not give secret key names, so the CLI cannot tell whether this deploy would remove secret env vars"
	}
	if read.EnvPreserved {
		return false, nil, ""
	}
	for _, k := range read.UserSetKeys() {
		if _, ok := bodyKeys[k]; !ok {
			keys = append(keys, k)
		}
	}
	if len(keys) == 0 {
		return false, nil, ""
	}
	return true, keys, "this server keeps only the secret env vars a deploy sends, and this credential may not read the values of the ones below to send them back"
}
