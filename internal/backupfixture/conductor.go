package backupfixture

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// Request is one request that the fake Conductor received.
type Request struct {
	Method   string
	Path     string
	RawQuery string
	Body     string
}

type answer struct {
	status int
	body   string
}

// Conductor is a loopback fake. A route answers its queued answers in order, and the last
// answer repeats. A route with no answer gives 404.
type Conductor struct {
	URL string

	mu       sync.Mutex
	requests []Request
	answers  map[string][]answer
	hooks    []hook
}

// New starts a fake Conductor and stops it when the test ends. It serves the manifest of
// Manifest on both manifest routes.
func New(t *testing.T) *Conductor {
	t.Helper()
	c := &Conductor{answers: map[string][]answer{}}
	server := httptest.NewServer(http.HandlerFunc(c.serve))
	t.Cleanup(server.Close)
	c.URL = server.URL

	manifestBody := encode(t, Manifest())
	for _, prefix := range []string{"", "/" + AccountID} {
		c.On(http.MethodGet, prefix+"/cli/manifest-version", http.StatusOK, `{"version":"1.0.0"}`)
		c.On(http.MethodGet, prefix+"/cli/manifest", http.StatusOK, manifestBody)
	}
	return c
}

// On queues one answer for a method and a target. The target is a path, or a path with its
// query string when the answer depends on the query.
func (c *Conductor) On(method, target string, status int, body string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	key := method + " " + target
	c.answers[key] = append(c.answers[key], answer{status, body})
}

func (c *Conductor) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	c.mu.Lock()
	c.requests = append(c.requests, Request{r.Method, r.URL.Path, r.URL.RawQuery, string(body)})
	key := r.Method + " " + r.URL.Path
	if r.URL.RawQuery != "" && len(c.answers[key+"?"+r.URL.RawQuery]) > 0 {
		key += "?" + r.URL.RawQuery
	}
	queue := c.answers[key]
	next := answer{http.StatusNotFound, `{"error":"not found"}`}
	if len(queue) > 0 {
		next = queue[0]
		if len(queue) > 1 {
			c.answers[key] = queue[1:]
		}
	}
	due := c.takeHooks(r.Method, r.URL.Path)
	c.mu.Unlock()
	for _, action := range due {
		action()
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(next.status)
	_, _ = io.WriteString(w, next.body)
}

// Requests returns the requests with this method whose path holds pathPart.
func (c *Conductor) Requests(method, pathPart string) []Request {
	c.mu.Lock()
	defer c.mu.Unlock()
	var found []Request
	for _, r := range c.requests {
		if r.Method == method && strings.Contains(r.Path, pathPart) {
			found = append(found, r)
		}
	}
	return found
}

// DeleteRequests returns the requests that ask for a delete of backup files.
func (c *Conductor) DeleteRequests() []Request {
	return c.Requests(http.MethodPost, "/backup-files/delete")
}

// Job serves one job in its final state. result is the raw JSON of the job result.
func (c *Conductor) Job(jobID, status, result string) {
	if result == "" {
		result = "null"
	}
	jobError := ""
	if status != "completed" {
		jobError = "the job did not finish"
	}
	c.On(http.MethodGet, "/jobs/"+jobID, http.StatusOK,
		fmt.Sprintf(`{"id":%q,"type":"fixture","status":%q,"error":%q,"result":%s}`, jobID, status, jobError, result))
	c.On(http.MethodGet, "/jobs/"+jobID+"/workitems", http.StatusOK,
		fmt.Sprintf(`{"jobId":%q,"workItems":[]}`, jobID))
}

// DeletePath is the delete route of the fixture integration.
const DeletePath = "/" + AccountID + "/integrations/" + IntegrationID + "/backup-files/delete"

// DeletionPath is the read route of one deletion of the fixture integration.
func DeletionPath(deletionID string) string {
	return "/" + AccountID + "/integrations/" + IntegrationID + "/backup-deletions/" + deletionID
}

// SetupHome gives the test its own HOME with a config that points at this fake, the cached
// manifest, and the environment of a signed-in CLI. It returns HOME.
func (c *Conductor) SetupHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	dir := filepath.Join(home, ".runos")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	config := fmt.Sprintf(`{"account_id":%q,"default_cluster_id":%q,"api_key":"test-key","conductor_url":%q}`,
		AccountID, ClusterID, c.URL)
	files := map[string]string{
		"config.json":      config,
		"manifest.json":    encode(t, Manifest()),
		"manifest.account": AccountID,
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", home)
	t.Setenv("RUNOS_API_KEY", "test-key")
	t.Setenv("RUNOS_ACCOUNT_ID", AccountID)
	t.Setenv("RUNOS_API_URL", c.URL)
	t.Setenv("RUNOS_CLUSTER_ID", "")
	os.Unsetenv("RUNOS_CLUSTER_ID")
	return home
}

func encode(t *testing.T, value any) string {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
