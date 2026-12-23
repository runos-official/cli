package output

import (
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/manifest"
)

// FCR 2525: the list of the typed keys put the whole reference in one cell of 40 characters.
func TestACredentialListShowsThePublicID(t *testing.T) {
	const id = "0b6f0000-0000-4000-8000-000000000001"
	definition := &manifest.Output{Type: "array", Fields: []manifest.OutputField{{Name: "credential"}, {Name: "state"}}}
	print := func(data string, asJSON bool) string {
		return captureStdout(t, func() {
			if err := NewFormatter(asJSON).Format([]byte(data), definition); err != nil {
				t.Fatal(err)
			}
		})
	}
	typed := `[{"credential":{"version":"v1","credentialType":"account_api_key","credentialId":"` + id + `","custodialAccountId":"acct1"},"state":"active"},
		{"credential":{"credentialType":"account_api_key","credentialId":"second"},"state":"unavailable"}]`
	out := print(typed, false)
	header, _, _ := strings.Cut(out, "\n")
	if got := strings.Join(strings.Fields(header), " "); got != "CREDENTIALID CREDENTIALTYPE CUSTODIALACCOUNTID VERSION STATE" {
		t.Errorf("header = %q", got)
	}
	for _, want := range []string{id, "account_api_key", "acct1", "second", "unavailable"} {
		if !strings.Contains(out, want) {
			t.Errorf("the table lacks %q:\n%s", want, out)
		}
	}
	if out := print(typed, true); !strings.Contains(out, `"credential": {`) {
		t.Errorf("--json lost the nested reference:\n%s", out)
	}
	// A credential that is no such reference keeps its one column.
	if out := print(`[{"credential":"plain","state":"active"}]`, false); !strings.HasPrefix(out, "CREDENTIAL ") {
		t.Errorf("a plain credential changed its column:\n%s", out)
	}
}
