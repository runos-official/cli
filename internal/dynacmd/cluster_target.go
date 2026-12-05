package dynacmd

import (
	"errors"
	"os"
	"strings"

	"github.com/runos-official/cli/internal/config"
	"github.com/runos-official/cli/internal/manifest"
	"github.com/spf13/cobra"
)

// clusterSource says where the cluster id of a manifest call comes from.
type clusterSource int

const (
	clusterNone clusterSource = iota
	clusterFromFlag
	clusterFromPositional
	clusterFromFile
	clusterFromDefault
	clusterFromEnv
)

// clusterTarget is the cluster a manifest call addresses.
type clusterTarget struct {
	id     string
	source clusterSource
}

// resolveClusterTarget is the one definition of the cluster of a manifest call. The executor,
// the destructive confirmation and the node name lookup all call it, so the prompt cannot
// name another cluster than the request addresses.
//
// Order: the --cid flag; the cid positional (I7-C / I7-D); the cid of the -f body file
// (finding 487); the default cluster, where RUNOS_CLUSTER_ID wins over the saved config.
//
// input is the collected input of the call. cfg may be nil: no default is read then.
func resolveClusterTarget(c *cobra.Command, cmdDef manifest.Command, args []string, input map[string]any, cfg *config.Config) clusterTarget {
	if c != nil {
		if f := c.Flags().Lookup("cid"); f != nil {
			if cid := f.Value.String(); cid != "" {
				return clusterTarget{cid, clusterFromFlag}
			}
		}
	}
	if cid := positionalArgForField(args, cmdDef, "cid"); cid != "" {
		return clusterTarget{cid, clusterFromPositional}
	}
	if cid := inputClusterID(cmdDef, input); cid != "" {
		return clusterTarget{cid, clusterFromFile}
	}
	if cfg == nil {
		return clusterTarget{}
	}
	cid := cfg.GetDefaultClusterID()
	switch {
	case cid == "":
		return clusterTarget{}
	case os.Getenv("RUNOS_CLUSTER_ID") != "":
		return clusterTarget{cid, clusterFromEnv}
	}
	return clusterTarget{cid, clusterFromDefault}
}

// inputClusterID reads the cid that the body file put in the collected input. Only a command
// that declares cid accepts the key in a file, and only a :cid endpoint reads it as the
// cluster of the call: on an account scoped command cid is an ordinary body value.
func inputClusterID(cmdDef manifest.Command, input map[string]any) string {
	if cmdDef.Input == nil || !addressesCluster(cmdDef) {
		return ""
	}
	for _, field := range cmdDef.Input.Fields {
		if field.Name == "cid" {
			// A file value that is not one string never reaches here: collectInput
			// refuses it (refuseInvalidFileSelectors).
			cid, _ := input["cid"].(string)
			return cid
		}
	}
	return ""
}

// AddressesCluster reports whether the endpoint of cmdDef carries the cluster id. Exported
// because internal/mcp asks the same question.
func AddressesCluster(cmdDef manifest.Command) bool {
	return addressesCluster(cmdDef)
}

func addressesCluster(cmdDef manifest.Command) bool {
	return strings.Contains(cmdDef.Endpoint, ":cid")
}

// errClusterIDRequired is the refusal of a :cid endpoint with no cluster from any source.
func errClusterIDRequired() error {
	return errors.New("cluster ID required: use --cid flag or set default with 'runos config set cid <cluster-id>'")
}
