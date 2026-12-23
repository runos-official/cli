package output

import (
	"strings"
	"testing"
)

// FCR 1997: one null element, or a null cluster list, lost the view of the whole account.
func TestMaintenanceViewKeepsTheAccountWhenTheClusterListIsDeviant(t *testing.T) {
	healthy := `{"cid":"abc","name":"one","nodes":[{"nid":"n1abc","name":"worker"}]}`
	for _, tc := range []struct{ name, clusters, want string }{
		{"a null element", "[null," + healthy + "]", "Cluster one (abc)"},
		{"a null list", "null", "This account has no clusters."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := `{"generatedAt":"2026-01-01T00:00:00Z","clusters":` + tc.clusters + `}`
			out := captureStdout(t, func() {
				if err := NewFormatter(false).Format([]byte(data), maintenanceOutputDef()); err != nil {
					t.Fatal(err)
				}
			})
			if !strings.Contains(out, tc.want) {
				t.Errorf("no %q in:\n%s", tc.want, out)
			}
			if strings.HasPrefix(tc.clusters, "[") && !lineWithBoth(out, "NODE", "STATUS") {
				t.Errorf("the healthy cluster lost its node table:\n%s", out)
			}
		})
	}
}
