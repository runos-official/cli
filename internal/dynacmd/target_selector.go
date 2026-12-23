package dynacmd

import (
	"errors"
	"fmt"
	"strings"

	"github.com/runos-official/cli/internal/manifest"
	"github.com/spf13/cobra"
)

// A target selector decides what a request addresses: the cluster, and every field that the
// endpoint binds as a path segment. A selector that the caller wrote and that names no one
// target is refused. It is never read as absent, which for the cluster means the default
// cluster, and never flattened into the URL.

// refuseEmptyCluster refuses an empty --cid or cid argument on a :cid endpoint. It is the
// shape of an unset shell variable, not a request for the default cluster.
func refuseEmptyCluster(c *cobra.Command, args []string, cmdDef manifest.Command) error {
	if !addressesCluster(cmdDef) {
		return nil
	}
	if f := c.Flags().Lookup("cid"); f != nil && f.Changed && ClusterIDFault(f.Value.String()) != "" {
		return errors.New("--cid is empty: pass a cluster id, or leave --cid out to use the default cluster")
	}
	if slot := positionalSlot(cmdDef, "cid"); slot >= 0 && slot < len(args) && ClusterIDFault(args[slot]) != "" {
		return errors.New("the cid argument is empty: pass a cluster id, or leave the argument out to use the default cluster")
	}
	return nil
}

// refuseInvalidFileSelectors refuses a -f body file whose value for a target selector names
// no one target. A value that a flag or an argument overrides is not read, so it passes.
func refuseInvalidFileSelectors(c *cobra.Command, args []string, cmdDef manifest.Command, path string, file map[string]any) error {
	if cmdDef.Input == nil {
		return nil
	}
	for _, field := range cmdDef.Input.Fields {
		value, present := file[field.Name]
		if !present || !selectsTarget(cmdDef, field.Name) || namedByCaller(c, args, cmdDef, field.Name) {
			continue
		}
		fault := selectorFault(field.Name, value)
		if fault == "" && rewrittenByYAML(path, field, value) {
			fault = "an unquoted value that YAML rewrites (quote it)"
		}
		if fault == "" {
			continue
		}
		return fmt.Errorf("body file %s: %s names no target, because it is %s. Give one value, or remove the key and name the target another way", path, field.Name, fault)
	}
	return nil
}

// selectsTarget reports whether the endpoint binds the field in the request path.
func selectsTarget(cmdDef manifest.Command, name string) bool {
	if name == "cid" {
		return addressesCluster(cmdDef)
	}
	path, _, _ := strings.Cut(cmdDef.Endpoint, "?")
	for _, segment := range strings.Split(path, "/") {
		if segment == ":"+name || segment == "{"+name+"}" {
			return true
		}
	}
	return false
}

// namedByCaller reports whether a flag or an argument gives the field, and so wins over the
// body file.
func namedByCaller(c *cobra.Command, args []string, cmdDef manifest.Command, name string) bool {
	if c.Flags().Changed(flagNameFor(name)) || (name == "id" && c.Flags().Changed("app")) {
		return true
	}
	return positionalArgForField(args, cmdDef, name) != ""
}

// rewrittenByYAML reports whether the URL would carry something else than the file spells,
// after YAML decoded an unquoted scalar and coerceBodyFileValue converted it. `id: 12345`
// passes; `id: 00123` would address 83.
func rewrittenByYAML(path string, field manifest.Field, value any) bool {
	if _, isString := value.(string); isString {
		return false
	}
	text, found := bodyFileScalarText(path, field.Name)
	return !found || text != QueryParamValue(coerceBodyFileValue(field.Type, value))
}

// selectorFault says why a body file value names no target, or "" for a usable value. The
// cluster id must be a string. Another path value may be a number or a boolean.
func selectorFault(name string, value any) string {
	fault := ClusterIDFault(value)
	switch fault {
	case faultNumber, faultBoolean, faultNotString:
		if name != "cid" {
			return ""
		}
		return "not a string (quote it, because YAML can rewrite an unquoted id)"
	}
	return fault
}

// PathArgumentFault says why the argument of a tool call that the endpoint binds in the request
// path names no one target, or "" for a usable value and for every other field. The cluster has
// its own rule (ClusterIDFault).
func PathArgumentFault(cmdDef manifest.Command, name string, value any, present bool) string {
	if name == "cid" || !selectsTarget(cmdDef, name) {
		return ""
	}
	if !present {
		return "missing"
	}
	return selectorFault(name, value)
}

// positionalSlot returns the argument index of a positional field, or -1.
func positionalSlot(cmdDef manifest.Command, name string) int {
	if cmdDef.Input == nil {
		return -1
	}
	slot := 0
	for _, f := range cmdDef.Input.Fields {
		if !f.Positional {
			continue
		}
		if f.Name == name {
			return slot
		}
		slot++
	}
	return -1
}
