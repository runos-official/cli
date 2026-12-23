package dynacmd

import (
	"fmt"
	"strings"

	"github.com/runos-official/cli/internal/config"
	"github.com/runos-official/cli/internal/manifest"
	"github.com/spf13/cobra"
)

// destructiveCall is what the confirmation says about one destructive call.
type destructiveCall struct {
	// target is the target line: positionals, the cluster, then every other chosen input.
	target string
	// backups is the sentence about the backup files, empty for a command without the option.
	backups string
	// clusterID is the cluster the line names, empty when the endpoint carries none. cfg is
	// the saved config the line was built from, nil when the line needed none.
	clusterID string
	cfg       *config.Config
}

// declaredInput is one input a command declares, with the manifest default.
type declaredInput struct {
	name       string
	def        any
	positional bool
}

// declaredInputs lists the inputs of cmdDef in the order of the target line: the fields in
// declaration order, the boolean flags, then the extra fields.
func declaredInputs(cmdDef manifest.Command) []declaredInput {
	var out []declaredInput
	if cmdDef.Input != nil {
		for _, f := range cmdDef.Input.Fields {
			out = append(out, declaredInput{name: f.Name, def: f.Default, positional: f.Positional})
		}
		for _, f := range cmdDef.Input.Flags {
			out = append(out, declaredInput{name: f.Name, def: f.Default})
		}
	}
	for _, f := range extraFieldsFor(cmdDef.Command) {
		out = append(out, declaredInput{name: f.Name, def: f.Default})
	}
	return out
}

// describeDestructiveCall reads the call the way the executor reads it (collectInput,
// resolveClusterTarget) and describes it. It fails, before any prompt, where the executor
// would fail on the same input.
//
// With no cobra command there is no input to collect: the line holds the positional
// arguments only.
func describeDestructiveCall(c *cobra.Command, cmdDef manifest.Command, args []string) (destructiveCall, error) {
	input := map[string]any{}
	var cluster clusterTarget
	var cfg *config.Config
	if c != nil {
		collected, err := collectInput(c, args, cmdDef)
		if err != nil {
			return destructiveCall{}, fmt.Errorf("failed to collect input: %w", err)
		}
		input = collected
		if err := validatePositionalFlagAgreement(args, cmdDef, input); err != nil {
			return destructiveCall{}, err
		}
		if addressesCluster(cmdDef) {
			if cluster, cfg, err = confirmationCluster(c, cmdDef, args, input); err != nil {
				return destructiveCall{}, err
			}
		}
	}
	line := targetLine{c: c, cmdDef: cmdDef, args: args, input: input, clusterID: cluster.id}
	line.addPositionals(cluster)
	if line.secretField != "" {
		return destructiveCall{}, fmt.Errorf("the value of %q has the shape of a RunOS secret, so it is not shown here and nothing was sent. Pass the public id, not the secret", line.secretField)
	}
	line.addCluster(cluster)
	positionals := len(line.entries)
	line.addInputs()
	return destructiveCall{
		target:    line.text(positionals, cluster),
		backups:   backupSentence(cmdDef, input, followRequested(c)),
		clusterID: cluster.id,
		cfg:       cfg,
	}, nil
}

// confirmationCluster resolves the cluster of a :cid call. The config is loaded only when
// the call itself names no cluster, and is then returned too.
func confirmationCluster(c *cobra.Command, cmdDef manifest.Command, args []string, input map[string]any) (clusterTarget, *config.Config, error) {
	if t := resolveClusterTarget(c, cmdDef, args, input, nil); t.source != clusterNone {
		return t, nil, nil
	}
	cfg, err := config.Load()
	if err != nil {
		return clusterTarget{}, nil, fmt.Errorf("failed to load config: %w", err)
	}
	t := resolveClusterTarget(c, cmdDef, args, input, cfg)
	if t.source == clusterNone {
		return clusterTarget{}, nil, errClusterIDRequired()
	}
	return t, cfg, nil
}

// targetLine builds the entries of one target line.
type targetLine struct {
	c      *cobra.Command
	cmdDef manifest.Command
	args   []string
	input  map[string]any
	// clusterID is the cluster of the line. The name lookup reads the node in that cluster.
	clusterID string
	entries   []string
	// printedCluster is set once an entry names the cluster.
	printedCluster bool
	// lookedUp keeps the prompt to one name lookup however many entries the line lists. It
	// counts the ATTEMPT, not the success, so a lookup that fails or times out is not
	// retried on a later entry and the operator waits the one deadline at most.
	lookedUp bool
	// secretField is the positional field that holds a RunOS secret, or "".
	secretField string
}

// addPositionals adds each positional field that has a value, as `<field name>=<value>`.
// The value follows buildEndpoint: the argument slot, else the collected input.
//
// A positional is the identifier in the request path, and the one thing the prompt exists to
// show, so the name based redaction does not apply to it: the positional of a credential
// revoke is the public id `credential`. A person can paste the leaked secret there instead
// (FCR 3173): secretField then names the field, and no entry carries the value.
func (l *targetLine) addPositionals(cluster clusterTarget) {
	if l.cmdDef.Input == nil {
		return
	}
	slot := -1
	for _, field := range l.cmdDef.Input.Fields {
		if !field.Positional {
			continue
		}
		slot++
		var value string
		if field.Name == "cid" && addressesCluster(l.cmdDef) && l.c != nil {
			// A default cluster is added with its marker by addCluster.
			if cluster.source == clusterFromDefault || cluster.source == clusterFromEnv {
				continue
			}
			value = cluster.id
			l.printedCluster = true
		} else if slot < len(l.args) && l.args[slot] != "" {
			value = l.args[slot]
		} else if v, ok := l.input[field.Name]; ok {
			value = QueryParamValue(v)
		}
		if value == "" {
			continue
		}
		if runosSecretPattern.MatchString(value) {
			l.secretField = field.Name
			return
		}
		l.entries = append(l.entries, field.Name+"="+printableValue(value)+l.nodeName(field.Name, value))
	}
}

// addCluster names the cluster of a :cid call that no positional entry named.
func (l *targetLine) addCluster(cluster clusterTarget) {
	if cluster.source == clusterNone || l.printedCluster {
		return
	}
	entry := "cid=" + printableValue(cluster.id)
	switch cluster.source {
	case clusterFromDefault:
		entry += " (the default cluster)"
	case clusterFromEnv:
		entry += " (the default cluster, from RUNOS_CLUSTER_ID)"
	}
	l.entries = append(l.entries, entry)
}

// addInputs adds every other input the call carries, as `<flag spelling>=<value>`: each one
// whose flag the caller set, and each one whose collected value differs from the manifest
// default, which catches every value of the -f file.
func (l *targetLine) addInputs() {
	if l.c == nil {
		return
	}
	for _, in := range declaredInputs(l.cmdDef) {
		if in.positional || (in.name == "cid" && addressesCluster(l.cmdDef)) {
			continue
		}
		flagName := flagNameFor(in.name)
		value, present := l.input[in.name]
		if !present || (!l.c.Flags().Changed(flagName) && isDefaultValue(value, in.def)) {
			continue
		}
		suffix := ""
		// A redacted value is not a node id and must not be looked up: `nid` matches no
		// redaction pattern today, and this guard keeps the secret off the wire if that
		// pattern ever widens.
		if !redactedInput(in.name) {
			suffix = l.nodeName(in.name, QueryParamValue(value))
		}
		l.entries = append(l.entries, flagName+"="+inputValueText(in.name, value)+suffix)
	}
}

// nodeName returns the node name part of an entry, for the first entry that names a node.
func (l *targetLine) nodeName(fieldName, value string) string {
	if l.lookedUp || value == "" || !(isNodeIDField(fieldName) || isEvictionHostname(l.cmdDef, fieldName)) {
		return ""
	}
	l.lookedUp = true
	return nodeNameSuffix(l.c, l.cmdDef, l.args, l.clusterID, fieldName, value)
}

// text joins the entries. A line with no entry says that no target was given. A cluster
// scoped command with an either-or rule keeps the hint when only the cluster is named
// (positionals is the number of positional and cluster entries).
func (l *targetLine) text(positionals int, cluster clusterTarget) string {
	if len(l.entries) == 0 {
		return destructiveVerb(l.cmdDef.Command) + noTargetGiven(l.cmdDef)
	}
	line := strings.Join(l.entries, " ")
	if cluster.source != clusterNone && len(l.entries) == positionals && len(exactlyOneOfFields(l.cmdDef.Command)) > 0 {
		line += noTargetGiven(l.cmdDef)
	}
	return line
}
