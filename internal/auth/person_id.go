package auth

import "github.com/runos-official/cli/internal/config"

// PersonID is the id of the person this CLI is signed in as, or "" when the
// credential is an API key or there is no sign-in. An access token does not
// carry the id, so it comes from the config, where the sign-in stored it.
func PersonID(cfg *config.Config) string {
	if Kind(cfg) != CredentialRoid {
		return ""
	}
	return cfg.Roid.PersonID
}
