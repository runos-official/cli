package manifest

import (
	"os"
	"path/filepath"
	"testing"
)

// FCR 240: an older CLI on the same HOME writes the list of every module into manifest.json and knows
// nothing of the files beside it. The version is the same when the account has no module on, so
// neither the account nor the version showed that the list is another one.
func TestAListFromAnOlderCLIIsNotUsed(t *testing.T) {
	const aid = "acct1"
	offlineConfig(t, aid)
	fake, srv := newFakeConductor(aid)
	defer srv.Close()
	fake.scopedVersion = fake.bareVersion
	fake.scopedManifest = `{"version":"45.3.0","commands":[{"command":"clusters/list"}]}`
	dir := t.TempDir()
	if _, err := NewLoader(srv.URL, dir).Load(); err != nil {
		t.Fatal(err)
	}
	asked := len(fake.served())

	if _, err := NewLoader(srv.URL, dir).Load(); err != nil || len(fake.served()) != asked {
		t.Fatalf("an unchanged list was asked for again: %v, %v", err, fake.served())
	}
	older := `{"version":"45.3.0","commands":[{"command":"clusters/list"},{"command":"vms/list"}]}`
	if err := os.WriteFile(filepath.Join(dir, manifestFileName), []byte(older), 0o600); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		m, err := NewLoader(srv.URL, dir).Load()
		if err != nil {
			t.Fatal(err)
		}
		if len(m.Commands) != 1 {
			t.Errorf("the list of the older CLI was used: %+v", m.Commands)
		}
	}
	if got := len(fake.served()) - asked; got != 2 {
		t.Errorf("%d requests, want one version check and one fetch: %v", got, fake.served()[asked:])
	}
}
