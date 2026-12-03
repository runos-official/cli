package dynacmd

import (
	"fmt"
	"net/http"
	"os"
	"runtime"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/config"
	"github.com/runos-official/cli/internal/manifest"
	"github.com/spf13/cobra"
)

func TestResolveClusterTarget(t *testing.T) {
	noCidField := postgresqlDelete
	accountScoped := manifest.Command{
		Command:  "cluster-domains/add",
		Endpoint: "/:aid/cluster-domains",
		Method:   http.MethodPost,
		Input:    &manifest.Input{Fields: []manifest.Field{{Name: "cid", Type: "string"}}},
	}
	cfg := &config.Config{DefaultClusterID: "dflt"}
	cases := []struct {
		name  string
		cmd   manifest.Command
		flag  string
		args  []string
		input map[string]any
		cfg   *config.Config
		env   string
		want  clusterTarget
	}{
		{name: "the flag wins over every other source", cmd: clustersDelete, flag: "fromflag", args: []string{"frompos"}, input: map[string]any{"cid": "fromfile"}, cfg: cfg, env: "fromenv", want: clusterTarget{"fromflag", clusterFromFlag}},
		{name: "the positional wins over the file", cmd: clustersDelete, args: []string{"frompos"}, input: map[string]any{"cid": "fromfile"}, cfg: cfg, want: clusterTarget{"frompos", clusterFromPositional}},
		{name: "the file wins over the default", cmd: clustersDelete, input: map[string]any{"cid": "fromfile"}, cfg: cfg, env: "fromenv", want: clusterTarget{"fromfile", clusterFromFile}},
		{name: "an empty file cid falls to the default", cmd: clustersDelete, input: map[string]any{"cid": ""}, cfg: cfg, want: clusterTarget{"dflt", clusterFromDefault}},
		{name: "a null file cid falls to the default", cmd: clustersDelete, input: map[string]any{"cid": nil}, cfg: cfg, want: clusterTarget{"dflt", clusterFromDefault}},
		{name: "a command without a cid field reads no file cid", cmd: noCidField, input: map[string]any{"cid": "stray"}, cfg: cfg, want: clusterTarget{"dflt", clusterFromDefault}},
		{name: "an account scoped body cid is not the cluster of the call", cmd: accountScoped, input: map[string]any{"cid": "bodyvalue"}, cfg: cfg, want: clusterTarget{"dflt", clusterFromDefault}},
		{name: "the config default", cmd: clustersDelete, cfg: cfg, want: clusterTarget{"dflt", clusterFromDefault}},
		{name: "the environment default", cmd: clustersDelete, cfg: cfg, env: "fromenv", want: clusterTarget{"fromenv", clusterFromEnv}},
		{name: "no source", cmd: clustersDelete, cfg: &config.Config{}, want: clusterTarget{"", clusterNone}},
		{name: "no config reads no default", cmd: clustersDelete, env: "fromenv", want: clusterTarget{"", clusterNone}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("RUNOS_CLUSTER_ID", tc.env)
			c := &cobra.Command{Use: "x"}
			c.Flags().String("cid", tc.flag, "")
			if got := resolveClusterTarget(c, tc.cmd, tc.args, tc.input, tc.cfg); got != tc.want {
				t.Errorf("resolveClusterTarget = %+v, want %+v", got, tc.want)
			}
		})
	}
}

// Finding 487: `clusters delete -f body.yaml` with `cid: other` in the file deleted the
// default cluster, because the executor read the cluster before it read the file.
func TestExecute_BodyFileCidAddressesThatCluster(t *testing.T) {
	cases := []struct {
		name string
		cmd  manifest.Command
		file string
		argv []string
		want string
	}{
		{name: "the file cid is the cluster", cmd: clustersDelete, file: "cid: other\ndeleteBackups: true\n", want: "DELETE /acct1/clusters/other?deleteBackups=true "},
		{name: "the positional still wins over the file", cmd: clustersDelete, file: "cid: other\n", argv: []string{"abc"}, want: "DELETE /acct1/clusters/abc?deleteBackups=false "},
		{name: "the flag still wins over the file", cmd: clustersDelete, file: "cid: other\n", argv: []string{"--cid", "abc"}, want: "DELETE /acct1/clusters/abc?deleteBackups=false "},
		{name: "a file without a cid keeps the default", cmd: clustersDelete, file: "deleteBackups: true\n", want: "DELETE /acct1/clusters/" + warnTestClusterID + "?deleteBackups=true "},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			argv := append(append([]string{}, tc.argv...), "-f", bodyFile(t, tc.file), "--yes")
			calls, err := runLeaf(t, tc.cmd, argv...)
			if err != nil {
				t.Fatalf("run: %v", err)
			}
			want := strings.Replace(tc.want, "/acct1/", "/"+warnTestAccountID+"/", 1)
			if len(calls) != 1 || calls[0] != want {
				t.Errorf("requests = %q, want [%q]", calls, want)
			}
		})
	}
}

// A file cid that is not an identifier is refused before the wire, as a --cid value is.
func TestExecute_BodyFileCidShapeIsRefused(t *testing.T) {
	calls, err := runLeaf(t, clustersDelete, "-f", bodyFile(t, "cid: ../other\n"), "--yes")
	if err == nil || !strings.Contains(err.Error(), "cluster id") {
		t.Fatalf("err = %v, want a cluster id refusal", err)
	}
	if len(calls) != 0 {
		t.Errorf("requests = %q, want none", calls)
	}
}

// An account scoped command that carries cid as a body field sends the same request as
// before the file cid became a cluster source.
func TestExecute_AccountScopedBodyCidIsUnchanged(t *testing.T) {
	add := manifest.Command{
		Command:  "cluster-domains/add",
		Endpoint: "/:aid/cluster-domains",
		Method:   http.MethodPost,
		Input: &manifest.Input{Fields: []manifest.Field{
			{Name: "cid", Type: "string"},
			{Name: "domain", Type: "string"},
		}},
	}
	for _, cid := range []string{"other", "Cluster Two (other)"} {
		calls, err := runLeaf(t, add, "-f", bodyFile(t, "cid: "+cid+"\ndomain: example.com\n"))
		if err != nil {
			t.Fatalf("cid %q: %v", cid, err)
		}
		want := "POST /" + warnTestAccountID + `/cluster-domains {"cid":"` + cid + `","domain":"example.com"}`
		if len(calls) != 1 || calls[0] != want {
			t.Errorf("requests = %q, want [%q]", calls, want)
		}
	}
}

// A -f path that is a pipe (`-f <(cat body.yaml)`) yields its content once. The command
// reads the file several times, so a second read returned nothing and the delete went to
// the default cluster without the options of the file.
func TestExecute_PipeBodyFileIsReadOnce(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no /dev/fd on windows")
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	path := fmt.Sprintf("/dev/fd/%d", r.Fd())
	// A later test can get the same descriptor number, and so the same path.
	t.Cleanup(func() { bodyFiles.Delete(path); _ = r.Close() })
	if _, err := w.WriteString("cid: other\ndeleteBackups: true\n"); err != nil {
		t.Fatalf("write the pipe: %v", err)
	}
	_ = w.Close()

	calls, err := runLeaf(t, clustersDelete, "-f", path, "--yes")
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	want := "DELETE /" + warnTestAccountID + "/clusters/other?deleteBackups=true "
	if len(calls) != 1 || calls[0] != want {
		t.Errorf("requests = %q, want [%q]", calls, want)
	}
}

// A pipe that failed to parse is drained. A second read must fail as the first one did, and
// must not return an empty body.
func TestLoadYAMLFile_PipeErrorIsKept(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no /dev/fd on windows")
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	path := fmt.Sprintf("/dev/fd/%d", r.Fd())
	t.Cleanup(func() { bodyFiles.Delete(path); _ = r.Close() })
	if _, err := w.WriteString("not: : valid : yaml"); err != nil {
		t.Fatalf("write the pipe: %v", err)
	}
	_ = w.Close()

	for read := 1; read <= 2; read++ {
		if body, err := loadYAMLFile(path); err == nil {
			t.Errorf("read %d: body = %v, want the parse error", read, body)
		}
	}
}

// The request carries what the confirmation read, also when the file changes while the
// operator reads the prompt.
func TestDescribeDestructiveCall_PinsTheBodyFile(t *testing.T) {
	url, _ := wireRecorder(t)
	warnEnv(t, url)
	path := bodyFile(t, "cid: shown\n")
	call, err := describeCall(t, clustersDelete, "-f", path)
	if err != nil {
		t.Fatalf("describe: %v", err)
	}
	if call.target != "cid=shown" {
		t.Fatalf("target = %q, want cid=shown", call.target)
	}
	if err := os.WriteFile(path, []byte("cid: swapped\n"), 0o600); err != nil {
		t.Fatalf("rewrite: %v", err)
	}
	body, err := loadYAMLFile(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if body["cid"] != "shown" {
		t.Errorf("the second read gave cid=%v, want shown", body["cid"])
	}
}
