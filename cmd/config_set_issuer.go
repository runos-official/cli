package cmd

import (
	"context"
	"fmt"

	"github.com/runos-official/cli/internal/config"
)

/*
catalogForURLSetter reads the CDN catalog for `config set api-url` and `config set console-url`
ONLY when the profile needs it to decide about its issuer: a profile written before the preset
provenance was recorded, holding an issuer that nobody chose (config.NeedsCatalogToClearIssuer).
Every other profile decides from its own record, so `config set` stays offline for them.

An unreadable catalog returns nil. The setter then keeps the issuer, because without the catalog
there is no evidence that the preset wrote it, and `runos login` decides at the gate.
*/
func catalogForURLSetter() *config.RemoteConfig {
	current, err := config.LoadLocal()
	if err != nil || !current.NeedsCatalogToClearIssuer() {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), issuerRefreshTimeout)
	defer cancel()
	rc, err := cdnConfig(ctx)
	if err != nil {
		return nil
	}
	return rc
}

// clearedIssuerNotice tells the person that a URL setter cleared the issuer of the previous
// environment, and the one step that completes the profile.
func clearedIssuerNotice(issuer string) string {
	return fmt.Sprintf("Note: the sign-in issuer %s belongs to the previous environment, so it was cleared.\n"+
		"Name the issuer of this environment: runos config set auth-issuer <issuer-url>\n"+
		"or sign in through Firebase: runos config set auth-issuer %s\n", issuer, authIssuerFirebase)
}
