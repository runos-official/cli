package dynacmd

import (
	"net/http"
	"strings"
	"testing"
)

// FCR 2565: findSecretValue answered "" for a match in a field with an
// empty name, which its callers read as no match. The bearer is written
// with a JSON escape, so the check of the raw bytes does not see it.
func TestExecute_ABearerInAnUnnamedFieldIsRefused(t *testing.T) {
	escaped := `\u0072` + strings.TrimPrefix(fakeLegacyPAT, "r")
	for name, body := range map[string]string{
		"top level":           `{"id":"k1","":"` + escaped + `"}`,
		"nested":              `{"id":"k1","":{"":"` + escaped + `"}}`,
		"in a list of values": `{"id":"k1","":["` + escaped + `"]}`,
	} {
		for _, jsonOutput := range []bool{false, true} {
			mode := "text"
			if jsonOutput {
				mode = "json"
			}
			t.Run(name+" "+mode, func(t *testing.T) {
				srv := warnStub(t, http.StatusOK, body)
				warnEnv(t, localhostURL(srv.URL))
				cmd := warnCmd(t, credListCmd, jsonOutput, false)

				read := captureSplit(t)
				err := NewExecutor(localhostURL(srv.URL)).Execute(cmd, []string{}, credListCmd)
				stdout, stderr := read()
				if err == nil {
					t.Error("the response was not refused")
				}
				for where, text := range map[string]string{"stdout": stdout, "stderr": stderr} {
					if strings.Contains(text, fakeLegacyPAT) || strings.Contains(text, escaped) {
						t.Errorf("the bearer reached %s: %q", where, text)
					}
				}
			})
		}
	}
}
