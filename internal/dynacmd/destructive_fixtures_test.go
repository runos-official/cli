package dynacmd

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/runos-official/cli/internal/manifest"
	"github.com/spf13/cobra"
)

// The command shapes of the backup delete contract, as the manifest declares them. Each
// delete carries the option as a boolean field. clustersDeleteFlagShape carries the same
// option in input.flags, because the manifest can declare a boolean either way.

var deleteBackupsField = manifest.Field{Name: "deleteBackups", Type: "boolean", Default: false}

var clustersDelete = manifest.Command{
	Command:  "clusters/delete",
	Endpoint: "/:aid/clusters/:cid",
	Method:   http.MethodDelete,
	Input: &manifest.Input{Fields: []manifest.Field{
		{Name: "cid", Type: "string", Positional: true, Required: true},
		deleteBackupsField,
	}},
}

var clustersDeleteFlagShape = manifest.Command{
	Command:  "clusters/delete",
	Endpoint: "/:aid/clusters/:cid",
	Method:   http.MethodDelete,
	Input: &manifest.Input{
		Fields: []manifest.Field{{Name: "cid", Type: "string", Positional: true, Required: true}},
		Flags:  []manifest.Flag{{Name: "deleteBackups", Default: false}},
	},
}

var postgresqlDelete = manifest.Command{
	Command:  "services/postgresql/{id}/delete",
	Endpoint: "/:aid/:cid/services/postgresql/:id",
	Method:   http.MethodDelete,
	Input: &manifest.Input{Fields: []manifest.Field{
		{Name: "id", Type: "string", Positional: true, Required: true},
		deleteBackupsField,
	}},
}

// metal3Delete is the one service delete that declares a second input.
var metal3Delete = manifest.Command{
	Command:  "services/metal3/{id}/delete",
	Endpoint: "/:aid/:cid/services/metal3/:id",
	Method:   http.MethodDelete,
	Input: &manifest.Input{Fields: []manifest.Field{
		{Name: "id", Type: "string", Positional: true, Required: true},
		{Name: "acknowledgeHostRemoval", Type: "boolean", Default: false},
		deleteBackupsField,
	}},
}

var backupFilesDelete = manifest.Command{
	Command:  "integrations/{integrationId}/backup-files/delete",
	Endpoint: "/:aid/integrations/:integrationId/backup-files/delete",
	Method:   http.MethodPost,
	Input: &manifest.Input{Fields: []manifest.Field{
		{Name: "integrationId", Type: "string", Positional: true, Required: true},
		{Name: "key", Type: "string"},
		{Name: "ownerKind", Type: "string", Enum: []string{"cluster", "service"}},
		{Name: "ownerId", Type: "string"},
		{Name: "trigger", Type: "string", Enum: []string{"files", "cluster_delete", "service_delete"}},
	}},
}

// credentialRevoke names its target in a positional field called credential: a public id.
var credentialRevoke = manifest.Command{
	Command:  "account/personal-access-tokens/revoke",
	Endpoint: "/:aid/personal-access-tokens/:credential/revoke",
	Method:   http.MethodPost,
	Input: &manifest.Input{Fields: []manifest.Field{
		{Name: "credential", Type: "string", Positional: true, Required: true},
	}},
}

// secretBearingDelete is a synthetic delete with secret-shaped inputs beside a positional.
var secretBearingDelete = manifest.Command{
	Command:  "things/{id}/delete",
	Endpoint: "/:aid/things/:id",
	Method:   http.MethodDelete,
	Input: &manifest.Input{Fields: []manifest.Field{
		{Name: "id", Type: "string", Positional: true, Required: true},
		{Name: "adminPassword", Type: "string"},
		{Name: "apiToken", Type: "string"},
		{Name: "options", Type: "object"},
		{Name: "credentials", Type: "object"},
		{Name: "reason", Type: "string"},
		{Name: "names", Type: "array"},
	}},
}

const longBackupKey = "runos-backups/etcd-cluster1/etcd_snapshot_2026_01_02T03_04_05Z.db.gz"

// leafFor builds the real leaf command of cmdDef, so a test reads the flags the builder
// registers and not a hand-made copy of them.
func leafFor(cmdDef manifest.Command, baseURL string) *cobra.Command {
	m := &manifest.Manifest{Commands: []manifest.Command{cmdDef}}
	leaf := NewBuilder(m, NewExecutor(baseURL)).buildLeafCommand("delete", cmdDef)
	leaf.SilenceErrors = true
	leaf.SilenceUsage = true
	return leaf
}

// describeCall parses argv on the real leaf and returns what the confirmation would show.
func describeCall(t *testing.T, cmdDef manifest.Command, argv ...string) (destructiveCall, error) {
	t.Helper()
	leaf := leafFor(cmdDef, "http://localhost:0")
	if err := leaf.ParseFlags(argv); err != nil {
		t.Fatalf("parse %v: %v", argv, err)
	}
	return describeDestructiveCall(leaf, cmdDef, leaf.Flags().Args())
}

// bodyFile writes a -f body file and returns its path.
func bodyFile(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "body.yaml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("write the body file: %v", err)
	}
	return path
}

// wireRecorder is a loopback server that records "METHOD URI BODY" for each request.
func wireRecorder(t *testing.T) (url string, calls func() []string) {
	t.Helper()
	var mu sync.Mutex
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		seen = append(seen, r.Method+" "+r.URL.RequestURI()+" "+string(body))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(srv.Close)
	return localhostURL(srv.URL), func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), seen...)
	}
}

// runLeaf runs the whole leaf command (confirmation, checks, executor) against a recorder
// with a saved config whose default cluster is warnTestClusterID.
func runLeaf(t *testing.T, cmdDef manifest.Command, argv ...string) ([]string, error) {
	t.Helper()
	url, calls := wireRecorder(t)
	warnEnv(t, url)
	leaf := leafFor(cmdDef, url)
	leaf.SetArgs(argv)
	read := captureSplit(t)
	err := leaf.Execute()
	read()
	return calls(), err
}
