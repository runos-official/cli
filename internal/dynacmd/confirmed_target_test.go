package dynacmd

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/runos-official/cli/internal/manifest"
	"github.com/spf13/cobra"
)

// The same defect as review finding 2354, inside the question itself: the name lookup read
// the saved default again, so the line could name cluster A and the node of cluster B.
func TestNodeNameLookupUsesTheClusterOfTheLine(t *testing.T) {
	cases := []struct {
		name  string
		cmd   manifest.Command
		args  []string
		flags []string
	}{
		{
			name: "a node id",
			cmd: manifest.Command{
				Command:  "nodes/{nid}/delete",
				Endpoint: "/:aid/:cid/nodes/:nid",
				Method:   http.MethodDelete,
				Input:    &manifest.Input{Fields: []manifest.Field{{Name: "nid", Type: "string", Positional: true, Required: true}}},
			},
			args: []string{testNodeID},
		},
		{
			name: "an eviction hostname",
			cmd: manifest.Command{
				Command:  "storage-groups/evict-node",
				Endpoint: "/:aid/:cid/storage-groups/evict-node",
				Method:   http.MethodPost,
				Input:    &manifest.Input{Fields: []manifest.Field{{Name: "hostname", Type: "string"}}},
			},
			flags: []string{"--hostname", "host-new"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var mu sync.Mutex
			var paths []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				paths = append(paths, r.URL.Path)
				mu.Unlock()
				fmt.Fprint(w, `{"name":"node-alpha"}`)
			}))
			t.Cleanup(srv.Close)
			url := localhostURL(srv.URL)
			warnEnv(t, url)
			// The lookup's own config read sees a default that changed after the line was built.
			changed := patConfig(url)
			changed.DefaultClusterID = "swapped"
			useNodeNameConfig(t, changed)

			c := &cobra.Command{Use: "x"}
			c.Flags().String("cid", "", "")
			c.Flags().String("hostname", "", "")
			if err := c.ParseFlags(tc.flags); err != nil {
				t.Fatalf("parse: %v", err)
			}
			if _, err := describeDestructiveCall(c, tc.cmd, tc.args); err != nil {
				t.Fatalf("describe: %v", err)
			}
			mu.Lock()
			defer mu.Unlock()
			if len(paths) != 1 || !strings.Contains(paths[0], "/"+warnTestClusterID+"/") {
				t.Errorf("lookups = %q, want one in cluster %s", paths, warnTestClusterID)
			}
		})
	}
}
