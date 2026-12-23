package dynacmd

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// FCR 426: the server refuses to evict a node id for which it knows no storage name. The question
// before that eviction looked like every other one.
func TestEvictionByNodeIDSaysWhenTheServerWillRefuse(t *testing.T) {
	const note = " (RunOS knows no storage name for this node, so the server refuses this eviction; use --hostname with the name in LINSTOR)"
	answer := func(outcome, hostname string) string {
		return `{"outcome":"` + outcome + `","hostname":` + hostname + `,"nid":null,"runosNodeName":"worker one","runosNid":"` + testNodeID +
			`","source":"nodes","candidateNids":[],"unavailableSources":[]}`
	}
	for _, tc := range []struct {
		name, target string
		status       int
		want         string
	}{
		{"no storage name", answer("missing_hostname", "null"), 200, " name=worker one" + note},
		{"matched", answer("matched", `"host-one"`), 200, " name=worker one"},
		{"no record", answer("no_record", `"host-one"`), 200, " name=worker one"},
		{"a read that did not finish", answer("unknown", "null"), 200, " name=worker one"},
		{"a server without the lookup", "not found", 404, " name=worker one"},
		{"a malformed answer", `{"outcome":"missing_hostname"}`, 200, " name=worker one"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if !strings.HasSuffix(r.URL.Path, "/storage-groups/evict-node-target") {
					fmt.Fprintf(w, `{"nid":%q,"name":"worker one"}`, testNodeID)
					return
				}
				if r.Method != http.MethodGet || r.URL.Query().Get("nid") != testNodeID || r.URL.Query().Has("hostname") {
					t.Errorf("unexpected request %s %s", r.Method, r.URL)
				}
				w.WriteHeader(tc.status)
				fmt.Fprint(w, tc.target)
			}))
			defer srv.Close()
			useNodeNameConfig(t, patConfig(localhostURL(srv.URL)))
			got := destructiveSummary(seedFlags(t, map[string]string{"nid": testNodeID}), evictionCommand, nil)
			if want := "nid=" + testNodeID + tc.want; got != want {
				t.Errorf("summary = %q\nwant      %q", got, want)
			}
		})
	}
}
