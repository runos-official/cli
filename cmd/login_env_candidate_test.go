package cmd

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/runos-official/cli/internal/config"
)

// FCR 3710: a catalog entry whose issuer belongs to another environment than its URLs. Login
// refuses it, and does so before it saves a profile or ends a sign-in on the word of that entry.
func TestLoginSavesNothingFromACatalogEntryOfTwoEnvironments(t *testing.T) {
	cases := []struct {
		name    string
		profile func() *config.Config
	}{
		{"a profile on the retired environment", signedInOnBeta},
		{"a profile with no issuer", func() *config.Config {
			cfg := &config.Config{}
			cfg.ApplyEnvironment("prod", gatePresetCons, gatePresetAPI)
			return cfg
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			home := isolateConfigEnv(t)
			if err := tc.profile().Save(); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(home, ".runos", "config.json")
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			ended := stubEndedSignIns(t)
			n := gateNetwork(t, map[string]http.Handler{
				gateCDNHost: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					rc := retiredCDN()
					prod := rc.Environments["prod"]
					prod.Auth.Issuer = gateDevIssuer
					rc.Environments["prod"] = prod
					w.Header().Set("Content-Type", "application/json")
					_ = json.NewEncoder(w).Encode(rc)
				}),
				"api.beta.example.com": stopHere(), "console.beta.example.com": stopHere(),
			})

			events, err := loginJSON(t)
			if refusals := eventsNamed(events, "error"); err == nil || len(refusals) != 1 || refusals[0].Reason != reasonEnvironmentMismatch {
				t.Errorf("err = %v, error events = %+v; want one %s", err, refusals, reasonEnvironmentMismatch)
			}
			after, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if string(before) != string(after) {
				t.Errorf("the saved profile changed:\nbefore %s\nafter  %s", before, after)
			}
			if *ended != 0 {
				t.Errorf("%d sign-ins were ended", *ended)
			}
			if got := n.count(gateIssuerHosts + " id.beta.example.com " + gateAuthHosts); got != 0 {
				t.Errorf("%d requests to an issuer or a Conductor: %v", got, n.paths)
			}
		})
	}
}
