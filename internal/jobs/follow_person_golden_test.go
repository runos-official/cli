package jobs

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

var updateFollowGolden = flag.Bool("update-follow-golden", false, "rewrite internal/jobs/testdata/person_follow.golden from the general follow")

const personFollowGolden = "testdata/person_follow.golden"

// personJobServer serves one job the way Conductor serves a job that a
// person started: the general job, work-item and log routes answer, and
// the deployment-progress route answers progressStatus (0 means the
// route does not exist, so the mux answers 404). The job runs one poll,
// then completes, so the follow prints two job states, two steps and
// their build-log lines.
type personJobServer struct {
	mu             sync.Mutex
	statusReads    int
	itemReads      int
	paths          []string
	progressStatus int
}

func (p *personJobServer) record(path string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.paths = append(p.paths, path)
}

func (p *personJobServer) seen() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.paths...)
}

func (p *personJobServer) handler(t *testing.T) http.Handler {
	base := "/jobs/" + testJobID
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.record(r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		enc := json.NewEncoder(w)
		switch {
		case r.URL.Path == base+"/deployment-progress":
			status := p.progressStatus
			if status == 0 {
				status = http.StatusNotFound
			}
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"error":"Job not found"}`))
		case r.URL.Path == base:
			p.mu.Lock()
			p.statusReads++
			n := p.statusReads
			p.mu.Unlock()
			state := "running"
			if n > 1 {
				state = "completed"
			}
			_ = enc.Encode(map[string]any{"id": testJobID, "type": "deploy", "status": state, "progress": "build"})
		case r.URL.Path == base+"/workitems":
			p.mu.Lock()
			p.itemReads++
			n := p.itemReads
			p.mu.Unlock()
			build, rollout := "running", "pending"
			if n > 1 {
				build, rollout = "completed", "completed"
			}
			_ = enc.Encode(map[string]any{"workItems": []map[string]any{
				{"id": "wi-build", "jobId": testJobID, "name": "Build image", "stepNumber": 1, "status": build},
				{"id": "wi-rollout", "jobId": testJobID, "name": "Roll out", "stepNumber": 2, "status": rollout},
			}})
		case strings.HasPrefix(r.URL.Path, base+"/workitems/") && strings.HasSuffix(r.URL.Path, "/logs"):
			item := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, base+"/workitems/"), "/logs")
			after := r.URL.Query().Get("after")
			var logs []map[string]string
			next := ""
			switch {
			case item == "wi-build" && after == "":
				logs = []map[string]string{{"id": "1", "message": "#1 FROM scratch"}, {"id": "2", "message": "#2 COPY . /app\n"}}
				next = "2"
			case item == "wi-build" && after == "2":
				logs = []map[string]string{{"id": "3", "message": "#3 exporting image"}}
				next = "3"
			case item == "wi-rollout" && after == "":
				logs = []map[string]string{{"id": "4", "message": "deployment demo rolled out"}}
				next = "4"
			}
			body := map[string]any{"workItemId": item, "logs": logs}
			if next != "" {
				body["nextCursor"] = next
			}
			_ = enc.Encode(body)
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			http.NotFound(w, r)
		}
	})
}

func newPersonJobService(t *testing.T, p *personJobServer) *Service {
	t.Helper()
	srv := httptest.NewServer(p.handler(t))
	t.Cleanup(srv.Close)
	orig := pollInterval
	pollInterval = time.Millisecond
	t.Cleanup(func() { pollInterval = orig })
	return &Service{baseURL: srv.URL, httpClient: srv.Client(), token: "fixture"}
}

// compareFollowGolden compares got with the capture of the general
// follow, or rewrites the capture under -update-follow-golden.
func compareFollowGolden(t *testing.T, got string) {
	t.Helper()
	if *updateFollowGolden {
		if err := os.MkdirAll(filepath.Dir(personFollowGolden), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(personFollowGolden, []byte(got), 0644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(personFollowGolden)
	if err != nil {
		t.Fatalf("read golden: %v", err)
	}
	if got != string(want) {
		t.Errorf("follow output differs from %s\n--- got ---\n%s--- want ---\n%s", personFollowGolden, got, want)
	}
}

// TestGeneralFollow_PersonJobGolden pins what a person sees when they
// follow their own deploy through the general follow: job states, work
// items and build-log lines. The golden file was captured from the code
// before story 491.
func TestGeneralFollow_PersonJobGolden(t *testing.T) {
	p := &personJobServer{}
	svc := newPersonJobService(t, p)
	var out bytes.Buffer
	if err := FollowJobWithServiceToWriter(context.Background(), svc, testJobID, &out); err != nil {
		t.Fatalf("follow: %v", err)
	}
	compareFollowGolden(t, out.String())
}
