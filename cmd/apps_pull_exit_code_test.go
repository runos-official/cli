package cmd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const pullManifest = `{"version":"1.0.0","commands":[
	{"command":"services/postgresql/add","method":"POST","endpoint":"/:aid/:cid/services/postgresql","input":{"fields":[{"name":"name","type":"string"}]}},
	{"command":"services/postgresql/{id}/update","method":"PATCH","endpoint":"/:aid/:cid/services/postgresql/:id","input":{"fields":[{"name":"id","type":"string","positional":true},{"name":"name","type":"string"}]}},
	{"command":"services/postgresql/{id}/show","method":"GET","endpoint":"/:aid/:cid/services/postgresql/:id","input":{"fields":[{"name":"id","type":"string","positional":true}]}}]}`

// pullWorld answers a GET of a path with its body. A body that starts with a status, as in
// "403 {}", has that status. The cluster k1 has the apps app01 and app02, which need nothing.
type pullWorld map[string]string

func newPullWorld() pullWorld {
	w := pullWorld{
		"/acc1/k1/apps":         `{"apps":[{"id":"app01","name":"first"},{"id":"app02","name":"second"}]}`,
		"/cli/manifest-version": `{"version":"1.0.0"}`,
		"/cli/manifest":         pullManifest,
	}
	for id, name := range map[string]string{"app01": "first", "app02": "second"} {
		app := "/acc1/k1/apps/" + id
		w[app] = `{"id":"` + id + `","name":"` + name + `","deployType":"cli","servicePortMappings":[{"port":3000,"standardHttps":true}]}`
		w[app+"/secret-env-vars"] = `{"envVars":{}}`
		w[app+"/env-vars"] = `{"envVars":{}}`
		w[app+"/secret-files"] = `{"files":[]}`
		w[app+"/overrides"] = `{"overrides":[]}`
		w[app+"/requires"] = `{}`
		w[app+"/cli-archives"] = `{"cid":"k1","appId":"` + id + `","archives":[]}`
	}
	return w
}

// pull runs the built CLI in dir.
func (w pullWorld) pull(t *testing.T, dir string, args ...string) (exit int, stdout, stderr string) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		body, found := w[r.URL.Path]
		status := http.StatusOK
		if !found {
			status, body = http.StatusNotFound, `{"error":"not found"}`
		} else if _, err := fmt.Sscanf(body, "%d ", &status); err == nil {
			body = body[4:]
		}
		body = strings.ReplaceAll(body, "{server}", "http://"+r.Host)
		rw.Header().Set("Content-Type", "application/json")
		rw.WriteHeader(status)
		_, _ = io.WriteString(rw, body)
	}))
	defer server.Close()
	setupDeployTestEnv(t, server.URL)

	command := exec.Command(cursorGuardBinary(t), append([]string{"apps", "pull"}, args...)...)
	command.Dir = dir
	var out, errOut bytes.Buffer
	command.Stdout, command.Stderr = &out, &errOut
	_ = command.Run()
	return command.ProcessState.ExitCode(), out.String(), errOut.String()
}

const refusedRead = `403 {"error":"Forbidden: admin role required"}`

// A pull that did not deliver all it was asked for ends with 1, keeps what it could write, and
// names what is missing.
func TestAPullThatIsNotCompleteDoesNotExitWithZero(t *testing.T) {
	const (
		first, second = "runos.k1.app01/runos.yaml", "runos.k1.app02/runos.yaml"
		service       = "runos.k1.app01/runos.service.k1.postgresql.pg1.yaml"
	)
	refuseSecond := func(w pullWorld) { w["/acc1/k1/apps/app02/secret-env-vars"] = refusedRead }
	needs := func(w pullWorld) {
		w["/acc1/k1/apps/app01/requires"] = `{"db":{"id":"pg1","type":"postgresql"},"cache":{"id":"pg2","type":"postgresql"}}`
		w["/acc1/k1/services/postgresql/pg1"] = `{"id":"pg1","name":"db"}`
		w["/acc1/k1/services/postgresql/pg2"] = `{"id":"pg2","name":"cache"}`
	}
	one := []string{"--app-id", "app01", "--cid", "k1"}
	all := []string{"--all", "--cid", "k1"}
	for _, tc := range []struct {
		name    string
		change  func(pullWorld)
		args    []string
		exit    int
		missing string
		files   []string
	}{
		{"every app", func(pullWorld) {}, all, 0, "", []string{first, second}},
		{"no app in the cluster", func(w pullWorld) { w["/acc1/k1/apps"] = `{"apps":[]}` }, all, 0, "", nil},
		{"the only app is refused", refuseSecond, []string{"--app-id", "app02", "--cid", "k1"}, 1, "second (app02)", nil},
		{"the app of a yaml file is refused", refuseSecond, []string{"local.yaml"}, 1, "second (app02)", nil},
		{"one of two apps is refused", refuseSecond, all, 1, "second (app02)", []string{first}},
		{"a secret file is refused", func(w pullWorld) {
			w["/acc1/k1/apps/app01/secret-files"] = `{"files":[{"filename":"a.pem","md5":"x"},{"filename":"b.pem","md5":"x"}]}`
			w["/acc1/k1/apps/app01/secret-files/a.pem"] = refusedRead
			w["/acc1/k1/apps/app01/secret-files/b.pem"] = refusedRead
		}, one, 1, "first (app01)", []string{first}},
		{"every service", needs, one, 0, "", []string{first, service}},
		{"a service is refused", func(w pullWorld) {
			needs(w)
			w["/acc1/k1/services/postgresql/pg2"] = refusedRead
		}, one, 1, "cache (app01)", []string{first, service}},
		{"no command list for the services", func(w pullWorld) {
			needs(w)
			delete(w, "/cli/manifest")
		}, one, 1, "(app01)", []string{first}},
		{"no command list and no service", func(w pullWorld) { delete(w, "/cli/manifest") }, one, 0, "", []string{first}},
		{"services not asked for", func(w pullWorld) {
			needs(w)
			delete(w, "/cli/manifest")
		}, append(one, "--no-services"), 0, "", []string{first}},
		{"no source was ever uploaded", func(pullWorld) {}, append(one, "--code"), 1, "first (app01)", []string{first}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newPullWorld()
			tc.change(w)
			for _, format := range []string{"text", "json"} {
				dir, args := t.TempDir(), tc.args
				local := "app: second\nid: app02\ncid: k1\naid: acc1\n"
				if err := os.WriteFile(filepath.Join(dir, "local.yaml"), []byte(local), 0o600); err != nil {
					t.Fatal(err)
				}
				if format == "json" {
					args = append(args[:len(args):len(args)], "--json")
				}
				exit, stdout, stderr := w.pull(t, dir, args...)
				if exit != tc.exit {
					t.Errorf("%s: exit code %d, want %d\nstdout: %s\nstderr: %s", format, exit, tc.exit, stdout, stderr)
				}
				for _, name := range tc.files {
					if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
						t.Errorf("%s: a file that could be pulled is not there: %v", format, err)
					}
				}
				if format == "json" {
					// One document. Its list of skipped parts says the same as the exit code.
					var summary pullSummary
					if err := json.Unmarshal([]byte(stdout), &summary); err != nil {
						t.Errorf("stdout is not one JSON document: %v\n%s", err, stdout)
					}
					if (len(summary.Skipped) > 0) != (tc.exit != 0) {
						t.Errorf("exit code %d with skipped = %+v", tc.exit, summary.Skipped)
					}
					continue
				}
				_, last, failed := strings.Cut(stderr, "Error: not everything was pulled: ")
				if failed != (tc.exit != 0) || !strings.Contains(last, tc.missing) {
					t.Errorf("stderr does not name %q at its end:\n%s", tc.missing, stderr)
				}
				if tc.missing != "" && strings.Count(last, tc.missing) > 1 && tc.missing != "(app01)" {
					t.Errorf("%q is named more than once: %s", tc.missing, last)
				}
			}
		})
	}
}
