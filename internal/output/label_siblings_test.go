package output

import (
	"encoding/json"
	"reflect"
	"testing"
)

// T11. The label rule of contract K4: a key `x` with a non-empty string
// sibling `xLabel` prints the label under the name `x`. The rule holds
// no field name and no state word, so each case uses invented keys.
func TestLabelSiblingsReplacesRawValueWithServerLabel(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"label wins over the raw value", `{"state":"a_raw","stateLabel":"A label"}`, `{"state":"A label"}`},
		{"a boolean takes its label", `{"desired":false,"desiredLabel":"Off"}`, `{"desired":"Off"}`},
		{"an empty label keeps the raw value", `{"state":"a_raw","stateLabel":"  "}`, `{"state":"a_raw"}`},
		{"a null label keeps the raw value", `{"flag":false,"flagLabel":null}`, `{"flag":false}`},
		{"an absent label keeps the raw value", `{"state":"a_raw"}`, `{"state":"a_raw"}`},
		{"a label with no base key prints under its own name", `{"modeLabel":"A label"}`, `{"modeLabel":"A label"}`},
		{"a null label with no base key stays", `{"modeLabel":null}`, `{"modeLabel":null}`},
		{"a label that is not a string changes nothing", `{"state":"a_raw","stateLabel":7}`, `{"state":"a_raw","stateLabel":7}`},
		{"a nested object follows the rule", `{"outer":{"state":"a_raw","stateLabel":"A label","n":1}}`, `{"outer":{"state":"A label","n":1}}`},
		{"an object inside an array follows the rule",
			`{"rows":[{"s":"a_raw","sLabel":"A label"},"plain",3]}`, `{"rows":[{"s":"A label"},"plain",3]}`},
		{"keys named label and Label are not siblings", `{"label":"l","Label":"L"}`, `{"label":"l","Label":"L"}`},
		{"the raw value of an object takes the label", `{"thing":{"a":1},"thingLabel":"A label"}`, `{"thing":"A label"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := decodeTestObject(t, tc.in)
			before := decodeTestObject(t, tc.in)
			got := labelObject(in)
			want := decodeTestObject(t, tc.want)
			if !reflect.DeepEqual(got, want) {
				t.Errorf("labelObject(%s)\n got  %#v\n want %#v", tc.in, got, want)
			}
			if !reflect.DeepEqual(in, before) {
				t.Errorf("labelObject changed its input: %#v", in)
			}
		})
	}
}

func decodeTestObject(t *testing.T, text string) map[string]any {
	t.Helper()
	obj, ok := decodeJSONObject([]byte(text))
	if !ok {
		t.Fatalf("test object is not a JSON object: %s", text)
	}
	return obj
}

// labelledKeyPaths walks a decoded response and calls visit for every
// object key that has a non-empty string label sibling. The tests use
// it to find every raw value the text view must never print.
func labelledKeyPaths(value any, visit func(obj map[string]any, key string)) {
	switch typed := value.(type) {
	case map[string]any:
		for key, label := range typed {
			base := key[:max(len(key)-len(labelSuffix), 0)]
			if base == "" || base+labelSuffix != key {
				continue
			}
			if text, ok := label.(string); ok && text != "" {
				if _, present := typed[base]; present {
					visit(typed, base)
				}
			}
		}
		for _, child := range typed {
			labelledKeyPaths(child, visit)
		}
	case []any:
		for _, child := range typed {
			labelledKeyPaths(child, visit)
		}
	}
}

// decodeFixtureAny decodes a fixture with UseNumber, as the renderer does.
func decodeFixtureAny(t *testing.T, data []byte) map[string]any {
	t.Helper()
	obj, ok := decodeJSONObject(data)
	if !ok {
		t.Fatalf("fixture is not a JSON object")
	}
	return obj
}

func encodeFixture(t *testing.T, obj map[string]any) []byte {
	t.Helper()
	data, err := json.Marshal(obj)
	if err != nil {
		t.Fatalf("encode fixture: %v", err)
	}
	return data
}
