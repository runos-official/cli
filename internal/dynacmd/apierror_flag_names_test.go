package dynacmd

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/manifest"
)

// FCR 3677: a refusal names the input of the API ("Pass acceptControlPlaneOutage=true"), and a
// person at a terminal has to type --accept-control-plane-outage.
func TestARefusalNamesTheFlagAPersonTypes(t *testing.T) {
	def := manifest.Command{
		Command: "nodes/reboot", Endpoint: "/:aid/:cid/nodes/{nid}/reboot", Method: http.MethodPost,
		Input: &manifest.Input{
			Fields: []manifest.Field{{Name: "nid", Type: "string", Required: true}, {Name: "recordOnly", Type: "boolean"}},
			Flags:  []manifest.Flag{{Name: "acceptControlPlaneOutage"}},
		},
	}
	const refusal = `{"error":"Refused. Pass acceptControlPlaneOutage=true to accept that, or recordOnly=true. otherInput=true is not an input here.","code":"cluster.outage"}`
	run := func(t *testing.T, jsonOutput bool) (string, error) {
		t.Helper()
		srv := stubNodeRead(t, http.StatusConflict, refusal)
		warnEnv(t, localhostURL(srv.URL))
		cmd := warnCmd(t, def, jsonOutput, false)
		if err := cmd.Flags().Set("nid", "aaa11"); err != nil {
			t.Fatal(err)
		}
		read := captureSplit(t)
		err := NewExecutor(localhostURL(srv.URL)).Execute(cmd, nil, def)
		stdout, _ := read()
		if err == nil {
			t.Fatal("the refusal is lost")
		}
		return stdout, err
	}

	t.Run("for a person", func(t *testing.T) {
		_, err := run(t, false)
		for _, want := range []string{"Pass --accept-control-plane-outage to accept that", "or --record-only.", "otherInput=true is not", "HTTP 409, cluster.outage"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("the message lacks %q: %v", want, err)
			}
		}
		var apiErr *APIError
		if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusConflict {
			t.Errorf("the typed error is gone: %#v", err)
		}
	})

	t.Run("--json keeps the message of the API", func(t *testing.T) {
		stdout, _ := run(t, true)
		var doc map[string]any
		if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
			t.Fatalf("%v: %s", err, stdout)
		}
		if got, _ := doc["error"].(string); !strings.Contains(got, "acceptControlPlaneOutage=true") {
			t.Errorf("error = %q", got)
		}
	})
}
