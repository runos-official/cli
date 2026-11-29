package deploy

import (
	"errors"
	"fmt"
	"net/http"
	"sort"
)

// SecretEnvMode says what a secret env read could learn from the server.
type SecretEnvMode string

// SecretEnvMode values. The server's answers alone select the mode; no
// flag or environment variable does.
//
//	SecretEnvValues           - the value read answered; Values holds them.
//	SecretEnvNames            - the value read was refused (401/403);
//	                            key names came from deploy-state.
//	SecretEnvNamesUnavailable - the value read was refused and
//	                            deploy-state answered 404 (an older
//	                            server): neither values nor names.
const (
	SecretEnvValues           SecretEnvMode = "values"
	SecretEnvNames            SecretEnvMode = "names"
	SecretEnvNamesUnavailable SecretEnvMode = "names_unavailable"
)

// SecretEnvSource is the pair of reads ReadSecretEnv makes. *Service
// implements it.
type SecretEnvSource interface {
	GetAppSecretEnvVars(appID string) (map[string]string, error)
	GetDeployState(appID string) (*DeployState, error)
}

// SecretEnvRead is the outcome of ReadSecretEnv. Values is set only in
// mode SecretEnvValues. Keys, PlatformInjectedKeys and EnvPreserved are
// set only in mode SecretEnvNames; the key lists are sorted.
type SecretEnvRead struct {
	Mode                 SecretEnvMode
	Values               map[string]string
	Keys                 []string
	PlatformInjectedKeys []string
	EnvPreserved         bool
}

// UserSetKeys returns the sorted secret key names that the user set:
// Keys without PlatformInjectedKeys. Empty outside mode SecretEnvNames.
func (r SecretEnvRead) UserSetKeys() []string {
	injected := make(map[string]bool, len(r.PlatformInjectedKeys))
	for _, k := range r.PlatformInjectedKeys {
		injected[k] = true
	}
	var out []string
	for _, k := range r.Keys {
		if !injected[k] {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

// ReadSecretEnv tries the secret value read and, only when the server
// refuses it with 401 or 403, reads the key names from deploy-state.
// Every other failure is returned unchanged as an error: a 5xx or a
// transport failure on either read, a 404 on the value read, and a 401
// or 403 on deploy-state. An error never means "not allowed" and never
// means "no secrets on the server".
func ReadSecretEnv(src SecretEnvSource, appID string) (SecretEnvRead, error) {
	values, err := src.GetAppSecretEnvVars(appID)
	if err == nil {
		return SecretEnvRead{Mode: SecretEnvValues, Values: values}, nil
	}
	if !isAuthRefusal(err) {
		return SecretEnvRead{}, err
	}

	state, stateErr := src.GetDeployState(appID)
	if stateErr != nil {
		if statusOf(stateErr) == http.StatusNotFound {
			return SecretEnvRead{Mode: SecretEnvNamesUnavailable}, nil
		}
		return SecretEnvRead{}, fmt.Errorf("secret values were refused (%v), and reading secret key names from deploy-state failed: %w", err, stateErr)
	}
	if state == nil || state.SecretEnvKeys == nil {
		return SecretEnvRead{}, fmt.Errorf("secret values were refused (%v), and the deploy-state answer carries no secretEnvKeys", err)
	}
	keys := append([]string(nil), state.SecretEnvKeys.Keys...)
	injected := append([]string(nil), state.SecretEnvKeys.PlatformInjectedKeys...)
	sort.Strings(keys)
	sort.Strings(injected)
	return SecretEnvRead{
		Mode:                 SecretEnvNames,
		Keys:                 keys,
		PlatformInjectedKeys: injected,
		EnvPreserved:         state.Capabilities.EnvPreserved,
	}, nil
}

func isAuthRefusal(err error) bool {
	s := statusOf(err)
	return s == http.StatusUnauthorized || s == http.StatusForbidden
}

func statusOf(err error) int {
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return apiErr.StatusCode
	}
	return 0
}
