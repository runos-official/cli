package output

import "slices"

// expandCredentialColumn replaces the column of a nested credential reference by one column for each
// of its parts (FCR 2525). As one cell the reference is cut, and the public id, which every later
// command needs, is lost. A reference is known by its credentialId.
func expandCredentialColumn(items []map[string]any, fields []string) []string {
	at := slices.Index(fields, "credential")
	if at < 0 {
		return fields
	}
	// The parts that a person looks for come first, the others in a stable order.
	first := []string{"credentialId", "credentialType", "custodialAccountId"}
	var rest []string
	known := false
	for _, item := range items {
		reference, _ := item["credential"].(map[string]any)
		known = known || reference["credentialId"] != nil
		for part := range reference {
			if !slices.Contains(first, part) && !slices.Contains(rest, part) {
				rest = append(rest, part)
			}
		}
	}
	if !known {
		return fields
	}
	slices.Sort(rest)
	var columns []string
	for _, part := range append(first, rest...) {
		if slices.ContainsFunc(items, func(item map[string]any) bool { return getNestedValue(item, "credential."+part) != nil }) {
			columns = append(columns, "credential."+part)
		}
	}
	return slices.Concat(fields[:at], columns, fields[at+1:])
}
