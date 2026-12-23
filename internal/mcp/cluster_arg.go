package mcp

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/runos-official/cli/internal/config"
	"github.com/runos-official/cli/internal/dynacmd"
	"github.com/runos-official/cli/internal/manifest"
)

// An MCP call never acts on a guessed cluster (findings 488 and 501, FCR 3275). A cid that
// the caller wrote and that names no cluster is refused. It is never read as absent, which
// means the default cluster, or on an account scoped command no filter at all. A destructive
// call on a cluster does not take the default cluster. The one exception is a declared empty
// value where no default applies (see resolveClusterArg).

const (
	// clusterArgName is the tool argument that names the cluster of a call.
	clusterArgName = "cid"

	explicitClusterDescription = "Cluster id. Required: a destructive call never uses the default cluster."
)

// clusterRule says how one tool call treats its cid argument.
type clusterRule struct {
	destructive    bool // the call is destructive: a refusal asks for an explicit cid
	defaultApplies bool // a call with no cid acts on the default cluster
	readsYAML      bool // the tool can read a YAML file, whose cluster comes before the default
	// The two below describe a cid field of a command that applies no default cluster.
	required      bool // the command requires the field
	emptyDeclared bool // the manifest declares "" as a value of the field (ruling K1a)
}

func manifestClusterRule(cmdDef manifest.Command, args map[string]any) clusterRule {
	rule := clusterRule{
		destructive:    dynacmd.IsDestructiveInvocation(cmdDef, args),
		defaultApplies: dynacmd.AddressesCluster(cmdDef),
	}
	if rule.defaultApplies || cmdDef.Input == nil {
		return rule
	}
	for _, field := range cmdDef.Input.Fields {
		if field.Name == clusterArgName {
			rule.required, rule.emptyDeclared = field.Required, field.AllowEmpty
		}
	}
	return rule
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
		_, yaml := tool.InputSchema.Properties["yaml_file"]
		return clusterRule{destructive: cluster && guarded, defaultApplies: cluster, readsYAML: yaml}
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

// refuseStaticSecretID refuses a RunOS secret as an id of a tool that is no manifest command. The
// tool would pass it to a runos program, where every user of the machine can read it (FCR 3173).
func refuseStaticSecretID(name string, args map[string]any) error {
	if name != "deploy" && staticToolGroup(name) == nil {
		return nil
	}
	for _, id := range []string{"app", "app_id", "service_id", "job_id"} {
		if value, ok := args[id]; ok {
			if err := dynacmd.RefuseSecretAsID(id, value); err != nil {
				return err
			}
		}
	}
	return nil
}

// resolveClusterArg returns the cluster id that args name, or "" when they name none. It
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
	// Ruling K1a: no cluster is guessed here, and "" is a documented value of the command,
	// for example to clear a stored cluster. Only the exact empty string passes.
	if rule.emptyDeclared && value == "" {
		return "", nil
	}
	text, _ := value.(string)
	if fault := dynacmd.ClusterIDFault(value); fault != "" {
		// The shared phrase calls blanks empty. A caller that wrote blanks reads it better so.
		if text != "" {
			fault = "a blank string"
		}
		return "", clusterArgRefusal(fault, rule)
	}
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
		return fmt.Errorf("%sPass a cluster id as a string%s", refusal, otherChoice(rule))
	}
	refusal += "A destructive call must name its cluster as an explicit cid argument. "
	if cfg, err := config.Load(); err == nil && cfg.GetDefaultClusterID() != "" {
		return fmt.Errorf("%sThe default cluster is %s; pass it as cid if that is the target.", refusal, cfg.GetDefaultClusterID())
	}
	return fmt.Errorf("%sNo default cluster is saved; use clusters_list to find the cluster id", refusal)
}

// otherChoice ends the refusal of a call that is not destructive with what the caller can
// send instead of a cluster id. A required field is never offered to be left out: a server
// can read an absent value as "clear".
func otherChoice(rule clusterRule) string {
	switch {
	case rule.defaultApplies && rule.readsYAML:
		return ", or leave cid out: the call then uses the cluster that its YAML file names, and the default cluster only when no file names one"
	case rule.defaultApplies:
		return ", or leave cid out to use the default cluster"
	case rule.emptyDeclared:
		return `, or exactly "" for the empty value that this command declares`
	case rule.required:
		return ": this tool applies no default cluster"
	}
	return ", or leave cid out: this tool applies no default cluster"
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
// instead of being cut to that id. The name is all that stands between the first "(" and the
// final ")": the server puts no rule on parentheses in a cluster name, and it refuses the
// characters of refusedInName.
func extractCID(cid string) string {
	id, label, found := strings.Cut(cid, " ")
	if !found || id == "" || !isClusterLabel(label) || isSeveralDisplayForms(strings.Map(dropJoinersAndTags, cid)) {
		return cid
	}
	return id
}

// isClusterLabel reports whether label holds, in parentheses, a name that is not empty and
// that a cluster can have.
func isClusterLabel(label string) bool {
	return len(label) > 2 && label[0] == '(' && label[len(label)-1] == ')' &&
		!strings.ContainsFunc(label, refusedInName)
}

// refusedInName reports whether r is a character that no cluster name can hold: a control
// character (Conductor validateName.ts), a line or paragraph separator, or an invisible
// format character (invisibleCharacters.ts). Text that holds one is no display form, so a
// second cluster behind it is never dropped. The server keeps joiners and flag tags in some
// places, so all of them pass here.
func refusedInName(r rune) bool {
	return !isJoinerOrTag(r) && unicode.In(r, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp)
}

// isJoinerOrTag reports whether r is U+200C, U+200D or a tag character of a flag.
func isJoinerOrTag(r rune) bool {
	return r == '\u200c' || r == '\u200d' || (r >= 0xE0020 && r <= 0xE007F)
}

// dropJoinersAndTags removes the invisible characters that pass in a name, for strings.Map.
// Between two display forms they would hide the second form.
func dropJoinersAndTags(r rune) rune {
	if isJoinerOrTag(r) {
		return -1
	}
	return r
}

// isSeveralDisplayForms reports whether text is two or more display forms in a row, each with
// its parentheses paired: "a (one) b (two)". Such text names more than one cluster. A name of
// the very shape "one) b (two" reads the same, so its caller passes the bare id. Text with a
// parenthesis that has no partner is one form, because a name can hold such a parenthesis.
func isSeveralDisplayForms(text string) bool {
	for forms := 1; ; forms++ {
		id, rest, found := strings.Cut(text, " ")
		if !found || id == "" || dynacmd.ValidateClusterIDShape(id) != nil {
			return false
		}
		end := closingParenthesis(rest)
		if end < 0 {
			return false
		}
		if end == len(rest)-1 {
			return forms > 1
		}
		if text, found = strings.CutPrefix(rest[end+1:], " "); !found {
			return false
		}
	}
}

// closingParenthesis returns the index of the ")" that closes the "(" at the start of s, or
// -1 when s starts with no "(" or never closes it.
func closingParenthesis(s string) int {
	if !strings.HasPrefix(s, "(") {
		return -1
	}
	depth := 0
	for i, r := range s {
		switch r {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}
