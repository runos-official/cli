package dynacmd

import (
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/runos-official/cli/internal/manifest"
)

// Review finding 2355: a cid key in the -f file that held null or an empty list read as
// absent, and the delete went to the default cluster. A list of one item was flattened into
// the cluster id.
func TestExecute_BodyFileClusterSelector(t *testing.T) {
	account := "/" + warnTestAccountID
	to := func(cid string) string { return "DELETE " + account + "/clusters/" + cid + "?deleteBackups=true " }
	cases := []struct {
		name string
		cid  string
		argv []string
		want string // the one request; empty means a refusal
		says string
	}{
		{name: "a string", cid: "cid: other\n", want: to("other")},
		{name: "a quoted number", cid: "cid: \"00123\"\n", want: to("00123")},
		{name: "an omitted key", cid: "", want: to(warnTestClusterID)},
		{name: "a null", cid: "cid:\n", says: "null"},
		{name: "an explicit null", cid: "cid: null\n", says: "null"},
		{name: "an empty string", cid: "cid: \"\"\n", says: "empty"},
		{name: "a blank string", cid: "cid: \"  \"\n", says: "empty"},
		{name: "an empty list", cid: "cid: []\n", says: "a list"},
		{name: "a list of one item", cid: "cid: [other]\n", says: "a list"},
		{name: "a map", cid: "cid: {id: other}\n", says: "a map"},
		{name: "an unquoted number, which YAML rewrites", cid: "cid: 00123\n", says: "quote"},
		{name: "a boolean", cid: "cid: true\n", says: "quote"},
		{name: "the positional wins over a bad file value", cid: "cid: []\n", argv: []string{"abc"}, want: to("abc")},
		{name: "the flag wins over a bad file value", cid: "cid:\n", argv: []string{"--cid", "abc"}, want: to("abc")},
		{name: "the positional flag form wins too", cid: "cid: [other]\n", argv: []string{"--cid=abc"}, want: to("abc")},
	}
	for _, cmd := range []manifest.Command{clustersDelete, clustersDeleteFlagShape} {
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				argv := append(append([]string{}, tc.argv...), "-f", bodyFile(t, tc.cid+"deleteBackups: true\n"))
				for _, yes := range []bool{true, false} {
					run := argv
					if yes {
						run = append(append([]string{}, argv...), "--yes")
					}
					calls, err := runLeaf(t, cmd, run...)
					if tc.want == "" {
						if err == nil || len(calls) != 0 {
							t.Fatalf("yes=%v: err = %v, requests = %q, want a refusal and no request", yes, err, calls)
						}
						if !strings.Contains(err.Error(), "cid") || !strings.Contains(err.Error(), tc.says) || strings.Contains(err.Error(), "requires confirmation") {
							t.Errorf("yes=%v: refusal %q, want the file value refused as %q before the question", yes, err, tc.says)
						}
						continue
					}
					if yes && (err != nil || len(calls) != 1 || calls[0] != tc.want) {
						t.Errorf("err = %v, requests = %q, want [%q]", err, calls, tc.want)
					}
					if !yes && (err == nil || !strings.Contains(err.Error(), "requires confirmation") || len(calls) != 0) {
						t.Errorf("a legitimate call must reach the question, got err = %v, requests = %q", err, calls)
					}
				}
			})
		}
	}
}

// A read with a bad file cid is refused the same way: it must not report the default cluster
// as the one the file asked for.
func TestExecute_BodyFileClusterSelectorOnARead(t *testing.T) {
	show := manifest.Command{
		Command:  "clusters/show",
		Endpoint: "/:aid/clusters/:cid",
		Method:   http.MethodGet,
		Input: &manifest.Input{Fields: []manifest.Field{
			{Name: "cid", Type: "string", Positional: true, Required: true},
			{Name: "view", Type: "string"},
		}},
	}
	calls, err := runLeaf(t, show, "-f", bodyFile(t, "cid:\n"))
	if err == nil || !strings.Contains(err.Error(), "null") || len(calls) != 0 {
		t.Errorf("err = %v, requests = %q, want a refusal and no request", err, calls)
	}
}

// An explicit empty --cid or cid argument is an unset shell variable. It is not a request
// for the default cluster.
func TestExecute_ExplicitEmptyClusterIsRefused(t *testing.T) {
	cases := []struct {
		name string
		cmd  manifest.Command
		argv []string
		want string
	}{
		{name: "an empty --cid on a service delete", cmd: postgresqlDelete, argv: []string{"svc1", "--cid", ""}},
		{name: "an empty --cid on a cluster delete", cmd: clustersDelete, argv: []string{"--cid="}},
		{name: "an empty --cid beside a body file", cmd: clustersDelete, argv: []string{"--cid=", "-f", "FILE"}},
		{name: "an empty cid argument", cmd: clustersDelete, argv: []string{""}},
		{name: "no cid at all keeps the default", cmd: postgresqlDelete, argv: []string{"svc1"}, want: "DELETE /" + warnTestAccountID + "/" + warnTestClusterID + "/services/postgresql/svc1?deleteBackups=false "},
		{name: "a cid keeps its meaning", cmd: postgresqlDelete, argv: []string{"svc1", "--cid", "abc"}, want: "DELETE /" + warnTestAccountID + "/abc/services/postgresql/svc1?deleteBackups=false "},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, yes := range []bool{true, false} {
				argv := append([]string{}, tc.argv...)
				for i := range argv {
					if argv[i] == "FILE" {
						argv[i] = bodyFile(t, "cid: other\n")
					}
				}
				if yes {
					argv = append(argv, "--yes")
				}
				calls, err := runLeaf(t, tc.cmd, argv...)
				if tc.want == "" {
					if err == nil || len(calls) != 0 || !strings.Contains(err.Error(), "empty") || strings.Contains(err.Error(), "requires confirmation") {
						t.Errorf("yes=%v: err = %v, requests = %q, want the empty cid refused before the question", yes, err, calls)
					}
					continue
				}
				if yes && (err != nil || len(calls) != 1 || calls[0] != tc.want) {
					t.Errorf("err = %v, requests = %q, want [%q]", err, calls, tc.want)
				}
			}
		})
	}
}

// The same rule on stdin, which can be read only once.
func TestExecute_StdinPathSelectorThatYAMLRewrites(t *testing.T) {
	for _, tc := range []struct{ body, want string }{
		{body: "id: 00123\n"},
		{body: "id: 12345\n", want: "DELETE /" + warnTestAccountID + "/" + warnTestClusterID + "/services/postgresql/12345?deleteBackups=false "},
	} {
		resetStdinYAMLCache(t)
		previous := os.Stdin
		t.Cleanup(func() { os.Stdin = previous; resetStdinYAMLCache(t) })
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatalf("pipe: %v", err)
		}
		os.Stdin = r
		if _, err := w.WriteString(tc.body); err != nil {
			t.Fatalf("write: %v", err)
		}
		_ = w.Close()
		calls, err := runLeaf(t, postgresqlDelete, "-f", "-", "--yes")
		_ = r.Close()
		if tc.want == "" {
			if err == nil || len(calls) != 0 {
				t.Errorf("%q: err = %v, requests = %q, want a refusal and no request", tc.body, err, calls)
			}
			continue
		}
		if err != nil || len(calls) != 1 || calls[0] != tc.want {
			t.Errorf("%q: err = %v, requests = %q, want [%q]", tc.body, err, calls, tc.want)
		}
	}
}

// Every other path selector of the -f file follows the same rule for a value that names no
// one target: it is refused, not flattened into the URL. An unquoted scalar passes when
// the URL carries it as the file spells it.
func TestExecute_BodyFilePathSelector(t *testing.T) {
	account := "/" + warnTestAccountID
	service := func(id string) string {
		return "DELETE " + account + "/" + warnTestClusterID + "/services/postgresql/" + id + "?deleteBackups=false "
	}
	notifyKey := manifest.Command{
		Command:  "account/notify-keys/{id}/delete",
		Endpoint: "/:aid/notify-keys/:id",
		Method:   http.MethodDelete,
		Input: &manifest.Input{Fields: []manifest.Field{
			{Name: "id", Type: "integer", Positional: true, Required: true},
			{Name: "reason", Type: "string"},
		}},
	}
	typed := manifest.Command{
		Command:  "services/remove",
		Endpoint: "/:aid/:cid/services/{type}",
		Method:   http.MethodDelete,
		Input:    &manifest.Input{Fields: []manifest.Field{{Name: "type", Type: "string"}}},
	}
	cases := []struct {
		name string
		cmd  manifest.Command
		file string
		argv []string
		want string
	}{
		{name: "a list of one id", cmd: postgresqlDelete, file: "id: [svc2]\n"},
		{name: "an empty list", cmd: postgresqlDelete, file: "id: []\n"},
		{name: "a null id", cmd: postgresqlDelete, file: "id:\n"},
		{name: "a map id", cmd: postgresqlDelete, file: "id: {a: b}\n"},
		{name: "a list integration id", cmd: backupFilesDelete, file: "integrationId: [intg2]\nkey: k\n"},
		{name: "a null path field that is not positional", cmd: typed, file: "type:\n"},
		{name: "a list for an integer id", cmd: notifyKey, file: "id: [42]\n"},
		{name: "a string id", cmd: postgresqlDelete, file: "id: svc2\n", want: service("svc2")},
		{name: "an unquoted number for a string id", cmd: postgresqlDelete, file: "id: 12345\n", want: service("12345")},
		{name: "a quoted leading zero", cmd: postgresqlDelete, file: "id: \"00123\"\n", want: service("00123")},
		{name: "a leading zero that YAML reads as octal", cmd: postgresqlDelete, file: "id: 00123\n"},
		{name: "an exponent that YAML reads as a number", cmd: postgresqlDelete, file: "id: 1e3\n"},
		{name: "an octal integer id", cmd: notifyKey, file: "id: 010\n"},
		{name: "a rewritten id behind an alias", cmd: backupFilesDelete, file: "key: &k 00123\nintegrationId: *k\n"},
		{name: "an integer id", cmd: notifyKey, file: "id: 42\n", want: "DELETE " + account + "/notify-keys/42 "},
		{name: "the argument wins over a bad file value", cmd: postgresqlDelete, file: "id: []\n", argv: []string{"svc1"}, want: service("svc1")},
		{name: "the flag wins over a bad file value", cmd: postgresqlDelete, file: "id:\n", argv: []string{"--id", "svc1"}, want: service("svc1")},
		{name: "a null body selector is the server's to judge", cmd: backupFilesDelete, file: "key:\n", argv: []string{"intg1"}, want: "POST " + account + `/integrations/intg1/backup-files/delete {"key":null}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			argv := append(append([]string{}, tc.argv...), "-f", bodyFile(t, tc.file), "--yes")
			calls, err := runLeaf(t, tc.cmd, argv...)
			if tc.want == "" {
				if err == nil || len(calls) != 0 {
					t.Errorf("err = %v, requests = %q, want a refusal and no request", err, calls)
				}
				return
			}
			if err != nil || len(calls) != 1 || calls[0] != tc.want {
				t.Errorf("err = %v, requests = %q, want [%q]", err, calls, tc.want)
			}
		})
	}
}
