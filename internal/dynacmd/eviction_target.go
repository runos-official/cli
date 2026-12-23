package dynacmd

import (
	"time"

	"github.com/runos-official/cli/internal/api"
	"github.com/runos-official/cli/internal/auth"
	"github.com/runos-official/cli/internal/manifest"
	"github.com/spf13/cobra"
)

const evictionLookupFailed = " (node identity lookup failed)"

func isEvictionHostname(cmdDef manifest.Command, fieldName string) bool {
	return cmdDef.Command == "storage-groups/evict-node" && flagNameFor(fieldName) == "hostname"
}

// noStorageName is the part of the question for a node id that has no storage name. The server
// refuses that eviction (FCR 426).
const noStorageName = " (RunOS knows no storage name for this node, so the server refuses this eviction; use --hostname with the name in LINSTOR)"

func isEvictionNodeID(cmdDef manifest.Command, fieldName string) bool {
	return cmdDef.Command == "storage-groups/evict-node" && isNodeIDField(fieldName)
}

// evictionHostnameSuffix uses the server's resolution without repeating its matching rules.
func evictionHostnameSuffix(c *cobra.Command, cmdDef manifest.Command, args []string, lineCluster, hostname string) string {
	target, finished := readEvictionTarget(c, cmdDef, args, lineCluster, "", hostname, nodeNameWorkerDone)()
	if !finished {
		return evictionLookupFailed
	}
	return evictionTargetSuffix(target)
}

// evictionNodeIDSuffix names the node as every other command does, and adds the one outcome that
// the server refuses. Both reads run at the same time, so the question waits for one deadline.
// Every other outcome, and a read that fails, adds nothing.
func evictionNodeIDSuffix(c *cobra.Command, cmdDef manifest.Command, args []string, lineCluster, nodeID string) string {
	wait := readEvictionTarget(c, cmdDef, args, lineCluster, nodeID, "", nil)
	suffix := ""
	if name := resolveNodeName(c, cmdDef, args, lineCluster, nodeID); name != "" {
		suffix = " name=" + name
	}
	if target, _ := wait(); target != nil && target.Outcome == api.EvictionMissingHostname {
		suffix += noStorageName
	}
	return suffix
}

// readEvictionTarget starts the advisory read for a node id or a hostname and returns the function
// that waits for it. That function gives nil for a read that failed, and false when the deadline,
// which starts here, passed first.
func readEvictionTarget(c *cobra.Command, cmdDef manifest.Command, args []string, lineCluster, nodeID, hostname string, done func()) func() (*api.EvictionTarget, bool) {
	result := make(chan *api.EvictionTarget, 1)
	loader := loadNodeNameConfig
	timer := time.NewTimer(nodeNameDeadline)
	go func() {
		defer func() {
			if done != nil {
				done()
			}
		}()
		cfg, err := loader()
		if err != nil || cfg == nil || !auth.HasCredentials(cfg) {
			result <- nil
			return
		}
		accountID := cfg.GetAccountID()
		clusterID := lookupCluster(c, cmdDef, args, lineCluster, cfg)
		if accountID == "" || clusterID == "" {
			result <- nil
			return
		}
		token, err := auth.ResolveToken(cfg)
		if err != nil || token == "" {
			result <- nil
			return
		}
		client := api.NewClientWithTimeout(cfg.GetAPIURLQuiet(), nodeNameDeadline)
		target, err := client.ReadEvictionTarget(accountID, clusterID, nodeID, hostname, token)
		if err != nil {
			result <- nil
			return
		}
		result <- target
	}()
	return func() (*api.EvictionTarget, bool) {
		defer timer.Stop()
		select {
		case target := <-result:
			return target, true
		case <-timer.C:
			return nil, false
		}
	}
}

func evictionTargetSuffix(target *api.EvictionTarget) string {
	if target == nil || target.Outcome == api.EvictionMissingHostname {
		return evictionLookupFailed
	}
	var suffix string
	switch target.Outcome {
	case api.EvictionMatched:
		suffix = " nid=" + target.RunosNID
		if name := nodeLabel(target.RunosNodeName); name != "" {
			suffix += " name=" + name
		}
	case api.EvictionNoRecord:
		if target.NID == nil {
			suffix = " (RunOS has no record of this machine)"
		} else {
			suffix = " (no current RunOS node record; device records remain)"
		}
	case api.EvictionAmbiguous:
		suffix = " (ambiguous hostname; CLI refuses to name one node)"
	case api.EvictionUnknown:
		suffix = " (current node identity could not be established)"
	default:
		return evictionLookupFailed
	}
	if target.NID != nil {
		suffix += " (device-record cleanup nid=" + *target.NID + "; only matching records for this hostname would be removed)"
	}
	return suffix
}
