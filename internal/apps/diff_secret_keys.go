package apps

import (
	"os"
	"sort"
)

// DiffStatus values for a secretEnv section that the credential could
// not compare by value. Neither is ever reported as in_sync.
//
//	StatusKeysMatch        - local and server hold the same secret key
//	                         names; the values were not compared.
//	StatusNamesUnavailable - the server gave neither values nor names
//	                         to this credential; nothing was compared.
const (
	StatusKeysMatch        DiffStatus = "keys_match"
	StatusNamesUnavailable DiffStatus = "names_unavailable"
)

// secretEnvDrifts reports whether a secretEnv status counts as drift for
// HasDrift. keys_match and names_unavailable do not: neither shows a
// difference the user can act on.
func secretEnvDrifts(s DiffStatus) bool {
	switch s {
	case StatusInSync, StatusKeysMatch, StatusNamesUnavailable:
		return false
	}
	return true
}

// ComputeSecretEnvKeyDiff compares the key names of the local secret env
// file against serverKeys, after it removes platformInjected names from
// both sides. It reads no value from the server and puts none in the
// result: UnifiedDiff stays empty, and AdditiveOnly and LocalIsSuperset
// stay false because values were not compared.
//
// Local file absent and the server holds user-set keys: local_missing.
// Both sides empty: keys_match (the caller decides whether to call it).
func ComputeSecretEnvKeyDiff(localPath string, serverKeys []string, platformInjected map[string]bool) (SectionDiff, error) {
	server := map[string]bool{}
	for _, k := range serverKeys {
		if !platformInjected[k] {
			server[k] = true
		}
	}

	localBytes, err := os.ReadFile(localPath)
	if err != nil && !os.IsNotExist(err) {
		return SectionDiff{}, err
	}
	local := map[string]bool{}
	for k := range parseEnvBytes(localBytes) {
		if !platformInjected[k] {
			local[k] = true
		}
	}

	diff := SectionDiff{Path: localPath, ServerOnlyKeys: keysOnlyIn(server, local), LocalOnlyKeys: keysOnlyIn(local, server)}
	switch {
	case os.IsNotExist(err) && len(server) > 0:
		diff.Status = StatusLocalMissing
	case len(diff.ServerOnlyKeys) > 0 || len(diff.LocalOnlyKeys) > 0:
		diff.Status = StatusDrift
	default:
		diff.Status = StatusKeysMatch
	}
	return diff, nil
}

func keysOnlyIn(a, b map[string]bool) []string {
	var out []string
	for k := range a {
		if !b[k] {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

// withNames returns a copy of set with names added. Nil-safe.
func withNames(set map[string]bool, names []string) map[string]bool {
	out := make(map[string]bool, len(set)+len(names))
	for k := range set {
		out[k] = true
	}
	for _, k := range names {
		out[k] = true
	}
	return out
}
