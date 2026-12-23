package manifest

import (
	"testing"
)

// FCR 707: after a switch of the environment, the command list of the other one stayed for an hour.
func TestTheCommandListFollowsTheAPIAddress(t *testing.T) {
	const aid = "acct1"
	offlineConfig(t, aid)
	first, firstServer := newFakeConductor(aid)
	defer firstServer.Close()
	second, secondServer := newFakeConductor(aid)
	defer secondServer.Close()
	second.scopedVersion = "49.0.0"
	second.scopedManifest = `{"version":"49.0.0","commands":[]}`
	dir := t.TempDir()

	load := func(url, want string) {
		t.Helper()
		m, err := NewLoader(url, dir).Load()
		if err != nil || m.Version != want {
			t.Fatalf("Load from %s: %+v, %v, want version %s", url, m, err, want)
		}
	}
	load(firstServer.URL, first.scopedVersion)
	load(secondServer.URL, "49.0.0")
	asked := len(second.served())
	load(secondServer.URL+"/", "49.0.0")
	if now := len(second.served()); now != asked {
		t.Errorf("the same address asked again: %v", second.served()[asked:])
	}
	// The other environment is down: its list is not known, and the commands stay.
	firstServer.Close()
	load(firstServer.URL, "49.0.0")
}
