package roidauth

import "encoding/json"

// Person is the name and the address that roid gives with a token answer, for display only. Both can
// be empty: an older roid sends neither.
type Person struct{ Name, Email string }

// UnmarshalJSON reads what has the expected shape and never fails, because a value for display must
// not lose a credential that roid already issued.
func (p *Person) UnmarshalJSON(data []byte) error {
	var fields map[string]json.RawMessage
	if json.Unmarshal(data, &fields) != nil {
		return nil
	}
	// A key that is missing or has another type leaves its value empty.
	_ = json.Unmarshal(fields["name"], &p.Name)
	_ = json.Unmarshal(fields["email"], &p.Email)
	return nil
}
