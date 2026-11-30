package output

import (
	"flag"
	"os"
	"path/filepath"
	"testing"
)

var updateMaintenanceGolden = flag.Bool("update-maintenance-golden", false, "rewrite testdata/maintenance/golden from the current renderer")

// maintenanceGoldenFixtures are the responses of a server that sends no
// account summary and no cluster state. Their golden text was written
// by the renderer at the base commit of story 577, before the verdict
// path existed, so this test proves that such a response still renders
// byte for byte as it did.
var maintenanceGoldenFixtures = []string{
	"full.json",
	"empty-account.json",
	"cluster-without-nodes.json",
	"cluster-nodes-null.json",
	"invented-status.json",
}

func TestMaintenanceViewPreSummaryResponseRendersAsBefore(t *testing.T) {
	for _, name := range maintenanceGoldenFixtures {
		t.Run(name, func(t *testing.T) {
			got := renderMaintenanceFixture(t, name)
			goldenPath := filepath.Join(maintenanceFixtureDir, "golden", name+".txt")
			if *updateMaintenanceGolden {
				if err := os.WriteFile(goldenPath, []byte(got), 0o644); err != nil {
					t.Fatalf("write golden %s: %v", goldenPath, err)
				}
			}
			want, err := os.ReadFile(goldenPath)
			if err != nil {
				t.Fatalf("read golden %s: %v", goldenPath, err)
			}
			if got != string(want) {
				t.Errorf("%s no longer renders as it did before the verdict path\n--- want ---\n%s\n--- got ---\n%s", name, want, got)
			}
		})
	}
}
