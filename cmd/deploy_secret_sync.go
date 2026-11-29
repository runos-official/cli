package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/runos-official/cli/internal/deploy"
)

// syncSecretEnv is the secret side of syncAppState. It reads the app's
// secret env through the phase (deploy.ReadSecretEnv, once per phase)
// and records the outcome on result for the pre-deploy secret guard.
//
//   - Values read: server-only keys, with their values, merge into the
//     local secret file (local wins), as before story 489.
//   - Names only (the credential may not read values): nothing is
//     written, neither the secret file nor the yaml's secretEnv path. A
//     note names the user-set keys the server holds that the local file
//     lacks.
//   - Read error: printed as an error and kept on result. It never
//     reads as "not allowed" or as "no secrets on the server". A 404 is
//     the first-deploy case (I3-D) and stays silent.
//
// secretPath is the resolved local secret file ("" when the yaml names
// none). The returned error is reserved for a failed file write.
func syncSecretEnv(src *deployStatePhase, deployConfig *deploy.DeployConfig, configDir, secretPath, cid string, result *syncResult) error {
	read, err := src.ReadSecretEnv(deployConfig.ID)
	result.secretRead, result.secretReadErr, result.secretReadDone = read, err, true
	if err != nil {
		if !isAPINotFound(err) {
			fmt.Fprintf(os.Stderr, "Error: failed to read secret env vars: %v\n", err)
		}
		return nil
	}

	localPath := secretPath
	if localPath == "" {
		localPath = filepath.Join(configDir, deploy.DefaultSecretEnvFilename(cid, deployConfig.ID))
	}

	switch read.Mode {
	case deploy.SecretEnvNames:
		printSecretNamesOnlySyncNote(localPath, serverKeysMissingLocally(localPath, read.UserSetKeys()))
		return nil
	case deploy.SecretEnvNamesUnavailable:
		fmt.Fprintf(os.Stderr, "Note: this credential may not read secret values, and this server does not give secret key names; secret env was not synced into %s.\n", filepath.Base(localPath))
		return nil
	}

	result.secretEnvVars = read.Values
	if len(read.Values) == 0 {
		return nil
	}
	if secretPath == "" {
		deployConfig.SecretEnv = deploy.DefaultSecretEnvFilename(cid, deployConfig.ID)
	}
	missing, err := mergeServerEnvIntoLocalFile(localPath, read.Values, deployConfig.SecretEnv, "secret env vars")
	if err != nil {
		return err
	}
	result.secretLocalMissingServerHas = missing
	return nil
}

// serverKeysMissingLocally returns the serverKeys the local env file at
// path does not hold. An absent or unreadable file holds no keys.
func serverKeysMissingLocally(path string, serverKeys []string) []string {
	local, _ := deploy.LoadEnvFile(path)
	var missing []string
	for _, k := range serverKeys {
		if _, ok := local[k]; !ok {
			missing = append(missing, k)
		}
	}
	return missing
}

func printSecretNamesOnlySyncNote(localPath string, missing []string) {
	fmt.Fprintf(os.Stderr, "Note: this credential may not read secret values; secret values were not synced into %s.\n", filepath.Base(localPath))
	if len(missing) > 0 {
		fmt.Fprintf(os.Stderr, "      Secret keys on the server but not in the local file: %s\n", strings.Join(missing, ", "))
	}
}
