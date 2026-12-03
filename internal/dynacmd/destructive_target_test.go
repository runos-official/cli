package dynacmd

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/runos-official/cli/internal/config"
	"github.com/runos-official/cli/internal/manifest"
	"github.com/spf13/cobra"
)

// Finding 486: the target line stopped at the first positional field, did not name the
// default cluster, and did not show a value that came from the -f body file.
func TestDescribeDestructiveCall_TargetLine(t *testing.T) {
	dflt := "cid=" + warnTestClusterID + " (the default cluster)"
	cases := []struct {
		name string
		cmd  manifest.Command
		argv []string
		file string
		env  string
		want string
	}{
		{name: "cluster delete names the option", cmd: clustersDelete, argv: []string{"abc", "--delete-backups"}, want: "cid=abc delete-backups=true"},
		{name: "cluster delete names the option of the flag shape", cmd: clustersDeleteFlagShape, argv: []string{"abc", "--delete-backups"}, want: "cid=abc delete-backups=true"},
		{name: "an unchanged default does not print", cmd: clustersDelete, argv: []string{"abc"}, want: "cid=abc"},
		{name: "an explicit false prints", cmd: clustersDelete, argv: []string{"abc", "--delete-backups=false"}, want: "cid=abc delete-backups=false"},
		{name: "the cid flag", cmd: clustersDelete, argv: []string{"--cid", "abc"}, want: "cid=abc"},
		{name: "the cid and the option from the file", cmd: clustersDelete, file: "cid: other\ndeleteBackups: true\n", want: "cid=other delete-backups=true"},
		{name: "the option from the file, flag shape", cmd: clustersDeleteFlagShape, argv: []string{"abc"}, file: "deleteBackups: true\n", want: "cid=abc delete-backups=true"},
		{name: "cluster delete without a cid names the default", cmd: clustersDelete, want: dflt},
		{name: "cluster delete without a cid, flag shape", cmd: clustersDeleteFlagShape, argv: []string{"--delete-backups"}, want: dflt + " delete-backups=true"},
		{name: "a service delete names the default cluster", cmd: postgresqlDelete, argv: []string{"svc1"}, want: "id=svc1 " + dflt},
		{name: "a service delete names the cid flag", cmd: postgresqlDelete, argv: []string{"svc1", "--cid", "other", "--delete-backups"}, want: "id=svc1 cid=other delete-backups=true"},
		{name: "a service delete with a second input", cmd: metal3Delete, argv: []string{"svc1", "--acknowledge-host-removal", "--delete-backups"}, want: "id=svc1 " + dflt + " acknowledge-host-removal=true delete-backups=true"},
		{name: "a positional public id is never redacted", cmd: credentialRevoke, argv: []string{"0b6f0000-0000-4000-8000-000000000001"}, want: "credential=0b6f0000-0000-4000-8000-000000000001"},
		{name: "the environment default says so", cmd: clustersDelete, env: "fromenv", want: "cid=fromenv (the default cluster, from RUNOS_CLUSTER_ID)"},
		{name: "backup delete by owner", cmd: backupFilesDelete, argv: []string{"intg1", "--owner-kind", "cluster", "--owner-id", "abc"}, want: "integrationId=intg1 owner-kind=cluster owner-id=abc"},
		{name: "backup delete by key prints the key in full", cmd: backupFilesDelete, argv: []string{"intg1", "--key", longBackupKey}, want: "integrationId=intg1 key=" + longBackupKey},
		{name: "backup delete by owner from the file", cmd: backupFilesDelete, argv: []string{"intg1"}, file: "ownerKind: service\nownerId: svc1\ntrigger: files\n", want: "integrationId=intg1 owner-kind=service owner-id=svc1 trigger=files"},
		{name: "the integration and the key from the file", cmd: backupFilesDelete, file: "integrationId: intg1\nkey: " + longBackupKey + "\n", want: "integrationId=intg1 key=" + longBackupKey},
		{name: "the positional flag form", cmd: backupFilesDelete, argv: []string{"--integration-id", "intg1", "--key", "k"}, want: "integrationId=intg1 key=k"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			url, calls := wireRecorder(t)
			warnEnv(t, url)
			t.Setenv("RUNOS_CLUSTER_ID", tc.env)
			argv := append([]string{}, tc.argv...)
			if tc.file != "" {
				argv = append(argv, "-f", bodyFile(t, tc.file))
			}
			call, err := describeCall(t, tc.cmd, argv...)
			if err != nil {
				t.Fatalf("describe: %v", err)
			}
			if call.target != tc.want {
				t.Errorf("target = %q, want %q", call.target, tc.want)
			}
			if got := calls(); len(got) != 0 {
				t.Errorf("requests = %q, want none", got)
			}
		})
	}
}

// Criterion 6: a secret-shaped input beside a positional prints as <redacted>, from a flag
// and from the -f file, at any depth.
func TestDescribeDestructiveCall_Redaction(t *testing.T) {
	const secret = "s3cr3t-canary"
	cases := []struct {
		name string
		argv []string
		file string
		want string
	}{
		{name: "from flags", argv: []string{"t1", "--admin-password", secret, "--api-token", secret}, want: "id=t1 admin-password=<redacted> api-token=<redacted>"},
		{name: "from the file", argv: []string{"t1"}, file: "adminPassword: " + secret + "\napiToken: " + secret + "\n", want: "id=t1 admin-password=<redacted> api-token=<redacted>"},
		{name: "a nested key of a map", argv: []string{"t1"}, file: "options:\n  host: db\n  password: " + secret + "\n  nested:\n    clientSecret: " + secret + "\n", want: "id=t1 options={host=db, nested={clientSecret=<redacted>}, password=<redacted>}"},
		{name: "a redacted parent redacts its whole value", argv: []string{"t1"}, file: "credentials:\n  user: " + secret + "\n", want: "id=t1 credentials=<redacted>"},
		{name: "a nested key from an object flag", argv: []string{"t1", "--options", "password=" + secret}, want: "id=t1 options={password=<redacted>}"},
		{name: "a map inside a list", argv: []string{"t1"}, file: "names:\n  - token: " + secret + "\n  - plain\n", want: "id=t1 names={token=<redacted>},plain"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			url, _ := wireRecorder(t)
			argv := append([]string{}, tc.argv...)
			if tc.file != "" {
				argv = append(argv, "-f", bodyFile(t, tc.file))
			}
			warnEnv(t, url)
			call, err := describeCall(t, secretBearingDelete, argv...)
			if err != nil {
				t.Fatalf("describe: %v", err)
			}
			if call.target != tc.want {
				t.Errorf("target = %q, want %q", call.target, tc.want)
			}
			calls, runErr := runLeaf(t, secretBearingDelete, argv...)
			if runErr == nil || len(calls) != 0 {
				t.Fatalf("err = %v, requests = %q, want a refusal and no request", runErr, calls)
			}
			if strings.Contains(runErr.Error(), secret) {
				t.Errorf("the refusal carries the secret: %v", runErr)
			}
		})
	}
}

// A value from a body file can hold any byte. No value can add a line, move the cursor or
// read as a second entry of the target line.
func TestDescribeDestructiveCall_SafePrinting(t *testing.T) {
	cases := []struct {
		name string
		file string
		want string
	}{
		{name: "a space", file: "reason: \"x cid=other\"\n", want: `id=t1 reason="x cid=other"`},
		{name: "a newline", file: "reason: \"x\\nProceed? [y/N] y\"\n", want: `id=t1 reason="x\nProceed? [y/N] y"`},
		{name: "an escape character", file: "reason: \"\\e[2Kx\"\n", want: `id=t1 reason="\x1b[2Kx"`},
		{name: "a direction override", file: "reason: \"a\\u202eb\"\n", want: `id=t1 reason="a\u202eb"`},
		{name: "an empty string", file: "reason: \"\"\n", want: `id=t1 reason=""`},
		{name: "a null", file: "reason: null\n", want: `id=t1 reason=null`},
		{name: "a list", file: "names: [a, b]\n", want: `id=t1 names=a,b`},
		{name: "a map key with a space", file: "options:\n  \"a b\": c\n", want: `id=t1 options={"a b"=c}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			call, err := describeCall(t, secretBearingDelete, "t1", "-f", bodyFile(t, tc.file))
			if err != nil {
				t.Fatalf("describe: %v", err)
			}
			if call.target != tc.want {
				t.Errorf("target = %q, want %q", call.target, tc.want)
			}
		})
	}
}

// The selectors of the backup file delete are the target. A later change of the redaction
// pattern must not hide them.
func TestBackupFileSelectorsAreNeverRedacted(t *testing.T) {
	for _, name := range []string{"key", "ownerKind", "owner-kind", "ownerId", "owner-id"} {
		if redactedFlagName(name) {
			t.Errorf("redactedFlagName(%q) = true, want false", name)
		}
	}
}

// The confirmation fails before the prompt where the executor would fail, with the
// executor's own text.
func TestDescribeDestructiveCall_Errors(t *testing.T) {
	cases := []struct {
		name     string
		cmd      manifest.Command
		argv     []string
		noConfig bool
		want     string
	}{
		{name: "no config file", cmd: clustersDelete, noConfig: true, want: "failed to load config"},
		{name: "an unreadable body file", cmd: clustersDelete, argv: []string{"abc", "-f", "/nonexistent/body.yaml"}, want: "failed to collect input: failed to load file"},
		{name: "an unknown key in the body file", cmd: clustersDelete, argv: []string{"abc", "-f", "UNKNOWN"}, want: "carries fields not accepted by clusters/delete: deleteBackup"},
		{name: "the flag and the positional disagree", cmd: clustersDelete, argv: []string{"abc", "--cid", "other"}, want: "ambiguous cid"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			url, _ := wireRecorder(t)
			warnEnv(t, url)
			if tc.noConfig {
				t.Setenv("HOME", t.TempDir())
				t.Setenv("RUNOS_API_KEY", "")
			}
			argv := append([]string{}, tc.argv...)
			for i, a := range argv {
				if a == "UNKNOWN" {
					argv[i] = bodyFile(t, "deleteBackup: true\n")
				}
			}
			_, err := describeCall(t, tc.cmd, argv...)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestDescribeDestructiveCall_NoClusterAnywhere(t *testing.T) {
	url, _ := wireRecorder(t)
	warnEnvWithoutDefaultCluster(t, url)
	_, err := describeCall(t, clustersDelete)
	if err == nil || err.Error() != errClusterIDRequired().Error() {
		t.Errorf("err = %v, want %v", err, errClusterIDRequired())
	}
}

// warnEnvWithoutDefaultCluster is warnEnv with a saved config that names no cluster.
func warnEnvWithoutDefaultCluster(t *testing.T, apiURL string) {
	t.Helper()
	warnEnv(t, apiURL)
	cfg := &config.Config{AccountID: warnTestAccountID, APIKey: warnTestPAT, ConductorURL: apiURL}
	if err := cfg.Save(); err != nil {
		t.Fatalf("save the config: %v", err)
	}
}

// The either-or hint stays on a cluster scoped command that names no target of its own.
func TestDescribeDestructiveCall_ClusterScopedEitherOrHint(t *testing.T) {
	evict := manifest.Command{
		Command:  "storage-groups/evict-node",
		Endpoint: "/:aid/:cid/storage-groups/evict-node",
		Method:   http.MethodPost,
		Input: &manifest.Input{Fields: []manifest.Field{
			{Name: "nid", Type: "string"},
			{Name: "hostname", Type: "string"},
		}},
	}
	url, _ := wireRecorder(t)
	warnEnv(t, url)
	call, err := describeCall(t, evict)
	if err != nil {
		t.Fatalf("describe: %v", err)
	}
	want := "cid=" + warnTestClusterID + " (the default cluster) (no target given: pass exactly one of --nid or --hostname)"
	if call.target != want {
		t.Errorf("target = %q, want %q", call.target, want)
	}
}

// A positional node id keeps its name when the line also carries the cluster and a flag.
func TestDescribeDestructiveCall_NodeNameBesideClusterAndFlag(t *testing.T) {
	nodeDelete := manifest.Command{
		Command:  "nodes/{nid}/delete",
		Endpoint: "/:aid/:cid/nodes/:nid",
		Method:   http.MethodDelete,
		Input: &manifest.Input{Fields: []manifest.Field{
			{Name: "nid", Type: "string", Positional: true, Required: true},
			{Name: "force", Type: "boolean"},
		}},
	}
	srv, requests := countingNodeRead(t)
	useNodeNameConfig(t, patConfig(localhostURL(srv.URL)))
	warnEnv(t, localhostURL(srv.URL))
	c := &cobra.Command{Use: "x"}
	c.Flags().String("cid", "", "")
	c.Flags().Bool("force", false, "")
	if err := c.ParseFlags([]string{"--force"}); err != nil {
		t.Fatalf("parse: %v", err)
	}
	call, err := describeDestructiveCall(c, nodeDelete, []string{testNodeID})
	if err != nil {
		t.Fatalf("describe: %v", err)
	}
	want := "nid=node-1 name=node-alpha cid=" + warnTestClusterID + " (the default cluster) force=true"
	if call.target != want {
		t.Errorf("target = %q, want %q", call.target, want)
	}
	if got := requests.Load(); got != 1 {
		t.Errorf("made %d node reads, want 1", got)
	}
}

// A node id flag beside a positional is on the line now, so it names the node.
func TestDestructiveSummary_NodeFlagBesideAPositional(t *testing.T) {
	removeNode := manifest.Command{
		Command: "storage-groups/{gid}/remove-node",
		Method:  http.MethodPost,
		Input: &manifest.Input{Fields: []manifest.Field{
			{Name: "gid", Type: "string", Positional: true, Required: true},
			{Name: "nid", Type: "string", Required: true},
		}},
	}
	srv, requests := countingNodeRead(t)
	useNodeNameConfig(t, patConfig(localhostURL(srv.URL)))
	got := destructiveSummary(seedFlags(t, map[string]string{"nid": testNodeID}), removeNode, []string{"sg-1"})
	if want := "gid=sg-1 nid=node-1 name=node-alpha"; got != want {
		t.Errorf("target = %q, want %q", got, want)
	}
	if count := requests.Load(); count != 1 {
		t.Errorf("made %d node reads, want 1", count)
	}
}

// The name lookup addresses the cluster the request addresses, also when the body file
// names that cluster.
func TestDescribeDestructiveCall_NodeLookupUsesTheFileCluster(t *testing.T) {
	nodeDrain := manifest.Command{
		Command:  "nodes/{nid}/drain",
		Endpoint: "/:aid/:cid/nodes/:nid/drain",
		Method:   http.MethodPost,
		Input: &manifest.Input{Fields: []manifest.Field{
			{Name: "nid", Type: "string", Positional: true, Required: true},
			{Name: "cid", Type: "string"},
		}},
	}
	var path atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path.Store(r.URL.Path)
		fmt.Fprint(w, `{"name":"node-alpha"}`)
	}))
	t.Cleanup(srv.Close)
	useNodeNameConfig(t, patConfig(localhostURL(srv.URL)))
	c := &cobra.Command{Use: "x"}
	c.Flags().String("cid", "", "")
	c.Flags().StringP("file", "f", "", "")
	if err := c.ParseFlags([]string{"-f", bodyFile(t, "cid: fromfile\n")}); err != nil {
		t.Fatalf("parse: %v", err)
	}
	call, err := describeDestructiveCall(c, nodeDrain, []string{testNodeID})
	if err != nil {
		t.Fatalf("describe: %v", err)
	}
	if want := "nid=node-1 name=node-alpha cid=fromfile"; call.target != want {
		t.Errorf("target = %q, want %q", call.target, want)
	}
	if got, _ := path.Load().(string); !strings.Contains(got, "/fromfile/") {
		t.Errorf("the node read went to %q, want the cluster of the file", got)
	}
}
