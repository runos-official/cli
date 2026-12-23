package manifest

import (
	"errors"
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

// The same without a list to fall back on: none is stored, or the stored one is of another account.
func TestARefusalPausesWithoutAStoredListOfTheAccountToo(t *testing.T) {
	const aid = "acct1"
	for _, tc := range []struct {
		name, listOf  string
		status, asked int
	}{
		{"no list, the sign-in expired", "", http.StatusUnauthorized, 2},
		{"no list, the credential may not read it", "", http.StatusForbidden, 2},
		{"a list of another account", "acct2", http.StatusUnauthorized, 1},
		{"no list, the server is in trouble", "", http.StatusBadGateway, 6},
	} {
		t.Run(tc.name, func(t *testing.T) {
			offlineConfig(t, aid)
			fake, srv := newFakeConductor(aid)
			defer srv.Close()
			fake.refuse("/"+aid+versionEndpoint, tc.status)
			fake.refuse("/"+aid+manifestEndpoint, tc.status)
			dir := t.TempDir()
			if tc.listOf != "" {
				seedCache(t, dir, `{"version":"45.3.0","commands":[]}`, tc.listOf)
			}
			for range 3 {
				_, err := NewLoader(srv.URL, dir).Load()
				if (err == nil) != (tc.listOf != "") {
					t.Fatalf("Load: %v", err)
				}
				var status *StatusError
				if err != nil && (!errors.As(err, &status) || status.Status != tc.status || errors.Is(err, ErrNotAuthenticated) != (tc.status == http.StatusUnauthorized)) {
					t.Errorf("the error does not name the refusal: %v", err)
				}
			}
			if asked := len(fake.served()); asked != tc.asked {
				t.Errorf("three commands sent %d requests, want %d: %v", asked, tc.asked, fake.served())
			}

			// Another credential is no longer the refused one.
			t.Setenv("RUNOS_API_KEY", "another-key")
			_, _ = NewLoader(srv.URL, dir).Load()
			if len(fake.served()) == tc.asked {
				t.Error("a new credential was held back by the refusal of the old one")
			}
		})
	}
}
