package dynacmd

import (
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/config"
	"github.com/runos-official/cli/internal/manifest"
)

// FCR 3312: another person who signs in to the same account during a delete took over the rest of
// it, and the audit log then named that person.
func TestTheConfirmationStaysWithThePersonWhoGaveIt(t *testing.T) {
	const api = "https://api.example.test"
	t.Setenv("RUNOS_ACCOUNT_ID", "")
	t.Setenv("RUNOS_API_URL", "")
	signedIn := func(person, apiKey string) *config.Config {
		cfg := &config.Config{AccountID: "acct1", ConductorURL: api, APIKey: apiKey, AuthIssuer: "https://id.example.test"}
		if person != "" {
			cfg.Roid = &config.RoidSignIn{Issuer: "https://id.example.test", PersonID: person}
		}
		return cfg
	}
	command := manifest.Command{Endpoint: "/:aid/clusters/:cid"}
	for _, tc := range []struct {
		name          string
		before, after *config.Config
		moved         bool
	}{
		{"the same person", signedIn("p1", ""), signedIn("p1", ""), false},
		{"another person", signedIn("p1", ""), signedIn("p2", ""), true},
		{"a key in place of the person", signedIn("p1", ""), signedIn("p1", "test-key"), true},
		{"the same key", signedIn("", "test-key"), signedIn("", "test-key"), false},
		{"a person in place of the key", signedIn("", "test-key"), signedIn("p2", ""), true},
		{"another key", signedIn("", "test-key"), signedIn("", "other-key"), true},
		{"signed out", signedIn("p1", ""), signedIn("", ""), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			moved := movedSignIn(SentTo(command, tc.before, api).StillSaved(tc.after))
			if (moved != nil) != tc.moved {
				t.Fatalf("moved = %v, want %v", moved, tc.moved)
			}
			if moved == nil {
				return
			}
			text := moved.sentence() + " " + moved.wayBack()
			if !strings.Contains(text, "the person who confirmed") || !strings.Contains(text, "acct1") || strings.Contains(text, "p1") || strings.Contains(text, "p2") {
				t.Errorf("the text does not say who may go on, or names a person id: %s", text)
			}
		})
	}
}
