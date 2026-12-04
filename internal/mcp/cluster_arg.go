package mcp

import (
	"fmt"
	"strings"

	"github.com/runos-official/cli/internal/config"
	"github.com/runos-official/cli/internal/dynacmd"
	"github.com/runos-official/cli/internal/manifest"
)

// An MCP call never acts on a guessed cluster (findings 488 and 501, FCR 3275). A cid that
// the caller wrote and that names no cluster is refused. It is never read as absent, which
// means the default cluster, or on an account scoped command no filter at all. A destructive
// call on a cluster does not take the default cluster.

const (
	// clusterArgName is the tool argument that names the cluster of a call.
	clusterArgName = "cid"

	explicitClusterDescription = "Cluster id. Required: a destructive call never uses the default cluster."
)

// clusterRule says how one tool call treats its cid argument.
type clusterRule struct {
	destructive    bool // the call is destructive: a refusal asks for an explicit cid
	defaultApplies bool // a call with no cid acts on the default cluster
}

func manifestClusterRule(cmdDef manifest.Command, args map[string]any) clusterRule {
	return clusterRule{
		destructive:    dynacmd.IsDestructiveInvocation(cmdDef, args),
		defaultApplies: dynacmd.AddressesCluster(cmdDef),
	}
}

// staticClusterRule judges a static tool by its built schema: it is destructive when it
// takes a cluster and declares its own confirm guard.
func staticClusterRule(tools []Tool, name string) clusterRule {
	for _, tool := range tools {
		if tool.Name != name {
			continue
		}
		_, cluster := tool.InputSchema.Properties[clusterArgName]
		_, guarded := tool.InputSchema.Properties[confirmArgName]
		return clusterRule{destructive: cluster && guarded, defaultApplies: cluster}
	}
	return clusterRule{}
}

// refuseStaticClusterArg applies resolveClusterArg to a tool that is no manifest command.
// A manifest command is judged in CommandExecutor.call, which also sends the second step of
// a backup delete.
func (s *Server) refuseStaticClusterArg(name string, args map[string]any) error {
	if name != "deploy" && staticToolGroup(name) == nil && !isManifestUpdateTool(name) && name != toolsEnableToolName {
		return nil
	}
	_, err := resolveClusterArg(args, staticClusterRule(s.buildTools(), name))
	return err
}

// resolveClusterArg returns the cluster id that args name, or "" when args carry no cid. It
// writes the id back into args, so that a body field, a query filter and a subprocess flag
// never see the display label (I16-C). It sends nothing.
func resolveClusterArg(args map[string]any, rule clusterRule) (string, error) {
	value, present := args[clusterArgName]
	if !present {
		if rule.destructive && rule.defaultApplies {
			return "", clusterArgRefusal("absent", rule)
		}
		return "", nil
	}
	if fault := dynacmd.ClusterIDFault(value); fault != "" {
		return "", clusterArgRefusal(fault, rule)
	}
	text, _ := value.(string)
	cid := extractCID(text)
	if err := dynacmd.ValidateClusterIDShape(cid); err != nil {
		return "", clusterArgRefusal(fmt.Sprintf("not a cluster id (%v)", err), rule)
	}
	args[clusterArgName] = cid
	return cid, nil
}

func clusterArgRefusal(fault string, rule clusterRule) error {
	refusal := "cid names no cluster, because it is " + fault + ". "
	if !rule.destructive {
		if !rule.defaultApplies {
			return fmt.Errorf("%sPass a cluster id as a string, or leave cid out: this tool applies no default cluster", refusal)
		}
		return fmt.Errorf("%sPass a cluster id as a string, or leave cid out to use the default cluster", refusal)
	}
	refusal += "A destructive call must name its cluster as an explicit cid argument. "
	if cfg, err := config.Load(); err == nil && cfg.GetDefaultClusterID() != "" {
		return fmt.Errorf("%sThe default cluster is %s; pass it as cid if that is the target.", refusal, cfg.GetDefaultClusterID())
	}
	return fmt.Errorf("%sNo default cluster is saved; use clusters_list to find the cluster id", refusal)
}

// requireExplicitCluster marks cid required on the schema of a command that is destructive
// on every call and acts on a cluster. A command that is destructive only for some inputs
// keeps its schema, and the call refuses it.
func requireExplicitCluster(tool *Tool, cmd manifest.Command) {
	if _, _, conditional := dynacmd.ConditionalReadOnly(cmd); conditional ||
		!dynacmd.IsDestructiveCommand(cmd) || !dynacmd.AddressesCluster(cmd) {
		return
	}
	prop := tool.InputSchema.Properties[clusterArgName]
	prop.Description = explicitClusterDescription
	tool.InputSchema.Properties[clusterArgName] = prop
	tool.InputSchema.Required = requireOnce(tool.InputSchema.Required, clusterArgName)
}

// extractCID returns the id of the display form "<id> (<cluster name>)". Every other string
// returns unchanged, so that text which only starts with an id is refused by its shape
// instead of being cut to that id.
func extractCID(cid string) string {
	id, label, found := strings.Cut(cid, " ")
	if !found || id == "" || !isClusterLabel(label) {
		return cid
	}
	return id
}

// isClusterLabel reports whether label is one name in parentheses: its last character closes
// its first. "(a) b (c)" is not one name.
func isClusterLabel(label string) bool {
	if len(label) < 3 || label[0] != '(' {
		return false
	}
	depth := 0
	for i, r := range label {
		switch r {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i == len(label)-1
			}
		}
	}
	return false
}
