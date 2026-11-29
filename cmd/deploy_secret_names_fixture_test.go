package cmd

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// fixtureStoredValue is the one secret value every names-only fixture
// stores. A test that finds this string in any output or on disk has
// caught a leak.
const fixtureStoredValue = "fixture-value-never-leaves-the-server"

// secretNamesFake is a recording Conductor double for the secret-env
// paths of the drift report, the env sync and the deploy guard. Each
// read answers the status the test sets. Status 0 on deploy-state means
// "answer the body"; a status of -1 closes the connection (transport
// failure).
type secretNamesFake struct {
	t *testing.T

	valueStatus int               // GET .../secret-env-vars
	values      map[string]string // body when valueStatus is 200

	stateStatus int    // GET .../deploy-state
	stateBody   string // raw JSON when stateStatus is 200

	mu           sync.Mutex
	paths        []string
	prepareBodys []string
}

// namesOnlyState builds a contract D deploy-state body for an app with
// these secret key names and no other state. capabilities is raw JSON
// ("" leaves the member out entirely).
func namesOnlyState(keys, platformInjected []string, capabilities string) string {
	m := map[string]any{
		"app":           map[string]any{"id": "ab123", "name": "demo", "deployType": "cli", "replicas": 1},
		"envVars":       map[string]string{},
		"secretEnvKeys": map[string]any{"keys": keys, "platformInjectedKeys": platformInjected},
		"secretFiles":   []any{},
		"overrides":     []any{},
		"requires":      map[string]any{},
		"dependencies":  []any{},
		"cliArchives":   map[string]any{"archives": []any{}},
		"networkAccess": []any{},
		"domains":       []any{},
	}
	if capabilities != "" {
		m["capabilities"] = json.RawMessage(capabilities)
	}
	b, _ := json.Marshal(m)
	return string(b)
}

func (f *secretNamesFake) record(p string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.paths = append(f.paths, p)
}

func (f *secretNamesFake) count(pred func(string) bool) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, p := range f.paths {
		if pred(p) {
			n++
		}
	}
	return n
}

func isPrepareRoute(p string) bool {
	return strings.Contains(p, "prepare-cli-deployment") || strings.Contains(p, "prepareCliDeployment")
}

func isSecretEnvKeysRoute(p string) bool { return strings.Contains(p, "/secret-env-keys") }

func closeConn(w http.ResponseWriter) {
	hj, ok := w.(http.Hijacker)
	if !ok {
		return
	}
	conn, _, err := hj.Hijack()
	if err == nil {
		conn.Close()
	}
}

func (f *secretNamesFake) serve(appID string) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		f.record(p)
		w.Header().Set("Content-Type", "application/json")
		switch {
		case isSecretEnvKeysRoute(p):
			// The route a key holding only apps.deploy may not read.
			w.WriteHeader(http.StatusForbidden)
			w.Write([]byte(`{"error":"forbidden"}`))
		case strings.HasSuffix(p, "/secret-env-vars"):
			switch f.valueStatus {
			case -1:
				closeConn(w)
			case http.StatusOK:
				vals := f.values
				if vals == nil {
					vals = map[string]string{}
				}
				json.NewEncoder(w).Encode(map[string]any{"envVars": vals})
			default:
				w.WriteHeader(f.valueStatus)
				w.Write([]byte(`{"error":"refused"}`))
			}
		case strings.HasSuffix(p, "/deploy-state"):
			switch f.stateStatus {
			case -1:
				closeConn(w)
			case 0, http.StatusOK:
				if f.stateBody == "" {
					// No body set: an older server without the route.
					http.NotFound(w, r)
					return
				}
				w.Write([]byte(f.stateBody))
			default:
				w.WriteHeader(f.stateStatus)
				w.Write([]byte(`{"error":"deploy-state refused"}`))
			}
		case strings.HasSuffix(p, "/env-vars"):
			w.Write([]byte(`{"envVars":{}}`))
		case strings.HasSuffix(p, "/dependencies"):
			w.Write([]byte(`[]`))
		case strings.Contains(p, "/domains"):
			w.Write([]byte(`[]`))
		case strings.HasSuffix(p, "/secret-files"):
			w.Write([]byte(`{"files":[]}`))
		case strings.HasSuffix(p, "/overrides"):
			w.Write([]byte(`[]`))
		case strings.HasSuffix(p, "/requires"):
			w.Write([]byte(`{}`))
		case strings.HasSuffix(p, "/cli-archives"):
			w.Write([]byte(`{"archives":[]}`))
		case isPrepareRoute(p):
			body, _ := io.ReadAll(r.Body)
			f.mu.Lock()
			f.prepareBodys = append(f.prepareBodys, string(body))
			f.mu.Unlock()
			w.Write([]byte(`{"jobId":"job-1","appId":"` + appID + `","uploadUrl":"/upload","token":"upload-tok","expiresAt":"2099-01-01T00:00:00Z"}`))
		case p == "/upload":
			w.WriteHeader(http.StatusOK)
		default:
			w.Write([]byte(`{"id":"` + appID + `","name":"demo","deployType":"cli","replicas":1}`))
		}
	}))
	f.t.Cleanup(srv.Close)
	return srv
}
