package dynacmd

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"

	"github.com/runos-official/cli/internal/auth"
	"github.com/runos-official/cli/internal/config"
	"github.com/runos-official/cli/internal/manifest"
	"github.com/spf13/cobra"
)

// The confirmation reads the saved config before the question, and the executor reads it
// again after the answer. The question has no time limit, so another shell can change the
// default cluster or the active account in between. The confirmation records where it said
// the request goes, and the executor refuses to send it anywhere else.

// Destination is where a request goes: the account and the cluster in its path, and, for a
// request that was sent, the API address. A part that the endpoint does not carry is empty.
type Destination struct {
	accountID string
	clusterID string
	apiURL    string
	// signer is the credential that signs the request (signedInAs), or "" when it is not recorded.
	// It is never printed.
	signer string
}

func destinationOf(cmdDef manifest.Command, cfg *config.Config, clusterID string) Destination {
	// The signer counts for every command: `DELETE /user/account` names no account, and acts on the
	// person who is signed in.
	d := Destination{signer: signedInAs(cfg)}
	if strings.Contains(cmdDef.Endpoint, ":aid") {
		d.accountID = cfg.GetAccountID()
	}
	if addressesCluster(cmdDef) {
		d.clusterID = clusterID
	}
	return d
}

// signedInAs tells one saved sign-in from another: the kind of the credential, and what the config
// knows of its owner. That is the person of a sign-in through the RunOS identity service, the time
// of a browser sign-in, which names no person, and a digest of a stored key. A renewed token of one
// sign-in changes none of them.
func signedInAs(cfg *config.Config) string {
	kind, owner := auth.Kind(cfg), ""
	switch kind {
	case auth.CredentialRoid:
		owner = cfg.Roid.PersonID
	case auth.CredentialInteractive:
		owner = cfg.SignedInAt
	case auth.CredentialStoredKey:
		owner = fmt.Sprintf("%x", sha256.Sum256([]byte(cfg.APIKey)))
	}
	return string(kind) + ":" + owner
}

// questionDestination is the destination of the call that the question is about to describe.
// It uses the config that the target line was built from, when the line needed one.
func questionDestination(cmdDef manifest.Command, call destructiveCall) (Destination, error) {
	cfg := call.cfg
	if cfg == nil {
		loaded, err := config.Load()
		if err != nil {
			return Destination{}, fmt.Errorf("failed to load config: %w", err)
		}
		cfg = loaded
	}
	return destinationOf(cmdDef, cfg, call.clusterID), nil
}

type confirmedKey struct{}

// rememberConfirmed keeps on the command the destination that a person confirmed, and after
// the send the destination of the confirmed request. nil means that no question was answered.
func rememberConfirmed(c *cobra.Command, d *Destination) {
	ctx := c.Context()
	if ctx == nil {
		ctx = context.Background()
	}
	c.SetContext(context.WithValue(ctx, confirmedKey{}, d))
}

// confirmedOf returns the destination that the command keeps, or nil.
func confirmedOf(c *cobra.Command) *Destination {
	ctx := c.Context()
	if ctx == nil {
		return nil
	}
	d, _ := ctx.Value(confirmedKey{}).(*Destination)
	return d
}

// refuseMovedDestination refuses a confirmed call whose account, cluster or sign-in is not the one
// of the question. A call with no question (--yes) passes.
func refuseMovedDestination(c *cobra.Command, cmdDef manifest.Command, cfg *config.Config, clusterID string) error {
	shown := confirmedOf(c)
	if shown == nil {
		return nil
	}
	now := destinationOf(cmdDef, cfg, clusterID)
	if now.accountID != shown.accountID {
		return movedError("account", shown.accountID, now.accountID)
	}
	if now.clusterID != shown.clusterID {
		return movedError("cluster", shown.clusterID, now.clusterID)
	}
	if now.signer != shown.signer {
		return errors.New("the sign-in changed while the question was open: this command would now run as another person or with another credential. Nothing was sent. Run the command again")
	}
	return nil
}

func movedError(what, was, now string) error {
	if now == "" {
		now = "not set"
	}
	return fmt.Errorf("the %s changed while the question was open: the question was about %s %s, and it is now %s. Nothing was sent. Run the command again", what, what, was, now)
}
