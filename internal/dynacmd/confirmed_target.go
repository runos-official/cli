package dynacmd

import (
	"context"
	"fmt"
	"strings"

	"github.com/runos-official/cli/internal/config"
	"github.com/runos-official/cli/internal/manifest"
	"github.com/spf13/cobra"
)

// The confirmation reads the saved config before the question, and the executor reads it
// again after the answer. The question has no time limit, so another shell can change the
// default cluster or the active account in between. The confirmation records where it said
// the request goes, and the executor refuses to send it anywhere else.

// destination is the account and the cluster in the request path. A part that the endpoint
// does not carry is empty.
type destination struct {
	accountID string
	clusterID string
}

func destinationOf(cmdDef manifest.Command, cfg *config.Config, clusterID string) destination {
	var d destination
	if strings.Contains(cmdDef.Endpoint, ":aid") {
		d.accountID = cfg.GetAccountID()
	}
	if addressesCluster(cmdDef) {
		d.clusterID = clusterID
	}
	return d
}

// questionDestination is the destination of the call that the question is about to describe.
// It uses the config that the target line was built from, when the line needed one.
func questionDestination(cmdDef manifest.Command, call destructiveCall) (destination, error) {
	if !strings.Contains(cmdDef.Endpoint, ":aid") && !addressesCluster(cmdDef) {
		return destination{}, nil
	}
	cfg := call.cfg
	if cfg == nil {
		loaded, err := config.Load()
		if err != nil {
			return destination{}, fmt.Errorf("failed to load config: %w", err)
		}
		cfg = loaded
	}
	return destinationOf(cmdDef, cfg, call.clusterID), nil
}

type confirmedKey struct{}

// rememberConfirmed keeps on the command the destination that a person confirmed. nil means
// that no question was answered.
func rememberConfirmed(c *cobra.Command, d *destination) {
	ctx := c.Context()
	if ctx == nil {
		ctx = context.Background()
	}
	c.SetContext(context.WithValue(ctx, confirmedKey{}, d))
}

// refuseMovedDestination refuses a confirmed call whose account or cluster is not the one of
// the question. A call with no question (--yes) passes.
func refuseMovedDestination(c *cobra.Command, cmdDef manifest.Command, cfg *config.Config, clusterID string) error {
	ctx := c.Context()
	if ctx == nil {
		return nil
	}
	shown, _ := ctx.Value(confirmedKey{}).(*destination)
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
	return nil
}

func movedError(what, was, now string) error {
	if now == "" {
		now = "not set"
	}
	return fmt.Errorf("the %s changed while the question was open: the question was about %s %s, and it is now %s. Nothing was sent. Run the command again", what, what, was, now)
}
