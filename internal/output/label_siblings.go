package output

import "strings"

// labelSuffix marks the display sibling of a state field. Contract K4
// of the node maintenance read: a state field `x` has a sibling
// `xLabel` that carries plain words, and a client prints the label and
// holds no word list.
const labelSuffix = "Label"

// labelObject returns a copy of a decoded response object in which
// every key `x` with a non-empty string sibling `xLabel` carries the
// label in place of its raw value, and the sibling is gone. The rule
// applies to nested objects and to objects inside arrays.
//
// The rule keys on the suffix alone. It names no field and no state
// word, so a label for a value or a field that a later server adds
// prints with no CLI change.
//
// An empty or null label says nothing: the sibling is dropped and the
// raw value prints, so an older server loses no fact. A label whose
// base key is absent prints under its own name. The input is never
// changed.
func labelObject(obj map[string]any) map[string]any {
	out := make(map[string]any, len(obj))
	for key, value := range obj {
		out[key] = labelValue(value)
	}
	for key, value := range obj {
		base, isLabel := strings.CutSuffix(key, labelSuffix)
		if !isLabel || base == "" {
			continue
		}
		if _, hasBase := obj[base]; !hasBase {
			continue
		}
		switch label := value.(type) {
		case nil:
			delete(out, key)
		case string:
			delete(out, key)
			if strings.TrimSpace(label) != "" {
				out[base] = label
			}
		}
	}
	return out
}

func labelValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		return labelObject(typed)
	case []any:
		out := make([]any, len(typed))
		for i, item := range typed {
			out[i] = labelValue(item)
		}
		return out
	}
	return value
}
