package manifest

import (
	"net/http"
	"testing"
	"time"

	"github.com/runos-official/cli/internal/cache"
)

// FCR 1390: after an expired sign-in every command asked for the version again.
func TestARefusedVersionCheckIsNotRepeatedByEveryCommand(t *testing.T) {
	const aid = "acct1"
	for _, tc := range []struct {
		name          string
		status, asked int
	}{
		{"the sign-in expired", http.StatusUnauthorized, 1},
		{"the credential may not read it", http.StatusForbidden, 1},
		{"the server is in trouble", http.StatusBadGateway, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			offlineConfig(t, aid)
			fake, srv := newFakeConductor(aid)
			defer srv.Close()
			fake.refuse("/"+aid+versionEndpoint, tc.status)
			dir := t.TempDir()
			seedCache(t, dir, `{"version":"45.3.0","commands":[]}`, aid)
			if err := cache.NewManager(dir).Set(versionCheckCacheKey, "45.3.0", -time.Hour); err != nil {
				t.Fatal(err)
			}
			for range 3 {
				if m, err := NewLoader(srv.URL, dir).Load(); err != nil || m.Version != "45.3.0" {
					t.Fatalf("Load: %v, %v", m, err)
				}
			}
			if asked := len(fake.served()); asked != tc.asked {
				t.Errorf("three commands sent %d requests, want %d: %v", asked, tc.asked, fake.served())
			}
		})
	}
}
