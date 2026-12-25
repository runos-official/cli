package jobs

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// pathLog records the paths a follow test server saw, so a test can
// prove which follow route served the job and that a final refusal
// reached no general job, work-item, raw-log or job-list route.
type pathLog struct {
	mu    sync.Mutex
	paths []string
}

func (p *pathLog) record(path string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.paths = append(p.paths, path)
}

func (p *pathLog) count(path string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	n := 0
	for _, got := range p.paths {
		if got == path {
			n++
		}
	}
	return n
}

func (p *pathLog) any(pred func(string) bool) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, got := range p.paths {
		if pred(got) {
			return true
		}
	}
	return false
}

const testJobID = "55555555-5555-4555-8555-555555555555"

func isLegacyJobRoute(path string) bool {
	if path == "/jobs/"+testJobID {
		return true
	}
	if path == "/jobs/"+testJobID+"/workitems" {
		return true
	}
	if strings.Contains(path, "/workitems/") && strings.Contains(path, "/logs") {
		return true
	}
	if strings.HasSuffix(path, "/jobs") && path != "/jobs/"+testJobID {
		return true
	}
	return false
}

// TestFollowJobProgressFirst_UsesProgressEndpointOnly: once the first
// progress read admits the caller, a deploy-only credential follows its
// own job through the progress endpoint alone, and the request log
// contains no general job, work-item or log request. The refusal rows
// live in TestFollowJobProgressFirst_Table.
func TestFollowJobProgressFirst_UsesProgressEndpointOnly(t *testing.T) {
	log := &pathLog{}
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		log.record(r.URL.Path)
		if r.URL.Path != "/jobs/"+testJobID+"/deployment-progress" {
			http.NotFound(w, r)
			return
		}
		calls++
		w.Header().Set("Content-Type", "application/json")
		state := "running"
		if calls >= 2 {
			state = "completed"
		}
		w.Write([]byte(`{"version":"runos.deployment-progress.v1","jobId":"` + testJobID + `","appId":"app01","state":"` + state + `","startedAt":"2026-01-01T00:00:00Z","updatedAt":"2026-01-01T00:00:01Z","stages":[{"id":"source_fetch","state":"` + state + `","message":"` + state + `"}]}`))
	}))
	t.Cleanup(srv.Close)

	orig := pollInterval
	pollInterval = time.Millisecond
	t.Cleanup(func() { pollInterval = orig })

	svc := &Service{baseURL: srv.URL, httpClient: srv.Client(), token: "t"}
	ctx := context.Background()
	var out bytes.Buffer
	_, err := FollowJobProgressFirst(ctx, svc, testJobID, &out)
	if err != nil {
		t.Fatalf("FollowJobProgressFirst: %v", err)
	}
	if calls < 2 {
		t.Fatalf("expected at least 2 progress polls to observe the running->completed transition, got %d", calls)
	}
	if log.any(isLegacyJobRoute) {
		t.Errorf("follow reached a general job/work-item/log route; paths = %v", log.paths)
	}
	if !strings.Contains(out.String(), "completed") {
		t.Errorf("output %q missing terminal completed state", out.String())
	}
}

// FCR 3971: the removed domains are printed once, before the stages, and
// only when the server names one.
func TestEmitProgressDelta_WarnsOnceAboutRemovedDomains(t *testing.T) {
	t.Setenv("GITHUB_ACTIONS", "")
	var out bytes.Buffer
	state := NewProgressFollowState()
	p := &DeploymentProgress{JobID: testJobID, State: "running", Stages: []ProgressStage{{ID: "queue_admission", State: "running"}}}
	emitProgressDelta(&out, p, state)
	p.RemovesDomains = []string{}
	emitProgressDelta(&out, p, state)
	if strings.Contains(out.String(), "custom domain") {
		t.Fatalf("a warning without a removed domain:\n%s", out.String())
	}
	p.RemovesDomains = []string{"web.example.com"}
	p.Stages = append(p.Stages, ProgressStage{ID: "build_start", State: "running"})
	emitProgressDelta(&out, p, state)
	emitProgressDelta(&out, p, state)
	got := out.String()
	if strings.Count(got, "Warning: This deploy removes 1 custom domain(s): web.example.com.") != 1 ||
		strings.Index(got, "Warning:") > strings.Index(got, "build_start") {
		t.Errorf("want one warning before the build stage:\n%s", got)
	}
}

// The --json shape of a progress-served follow has the two fields, and
// its error keeps the fixed text.
func TestProgressToJobStatus_CarriesTheReason(t *testing.T) {
	reason := &ProgressFailure{Code: "deploy.alias_changed", Message: "linked elsewhere"}
	got := ProgressToJobStatus(&DeploymentProgress{JobID: testJobID, State: "failed", Failure: reason, RemovesDomains: []string{"web.example.com"}})
	if got.Failure != reason || len(got.RemovesDomains) != 1 || got.Error != "deployment failed" {
		t.Errorf("got %+v", got)
	}
}

// TestProgressToJobStatus is the colocated unit test finding 1409
// asks for: a table over every published DeploymentProgress state
// (running, completed, failed, cancelled, timed_out), asserting the
// exact JobStatus fields the mapping produces. A mutation that dropped
// ID or Status, or that stopped setting Error on a terminal failure
// state, would fail one of these rows.
func TestProgressToJobStatus(t *testing.T) {
	cases := []struct {
		name       string
		progress   *DeploymentProgress
		wantStatus string
		wantError  string
		wantStep   string
		wantProg   string
	}{
		{
			name:       "running, no stages yet",
			progress:   &DeploymentProgress{JobID: testJobID, State: "running"},
			wantStatus: "running",
		},
		{
			name: "running with a stage",
			progress: &DeploymentProgress{JobID: testJobID, State: "running", Stages: []ProgressStage{
				{ID: "source_fetch", State: "completed", Message: "completed"},
				{ID: "build_start", State: "running", Message: "started"},
			}},
			wantStatus: "running",
			wantStep:   "build_start",
			wantProg:   "started",
		},
		{
			name:       "completed",
			progress:   &DeploymentProgress{JobID: testJobID, State: "completed"},
			wantStatus: "completed",
		},
		{
			name:       "failed sets Error",
			progress:   &DeploymentProgress{JobID: testJobID, State: "failed"},
			wantStatus: "failed",
			wantError:  "deployment failed",
		},
		{
			name:       "cancelled sets Error",
			progress:   &DeploymentProgress{JobID: testJobID, State: "cancelled"},
			wantStatus: "cancelled",
			wantError:  "deployment cancelled",
		},
		{
			name:       "timed_out sets Error (a state JobStatus never otherwise publishes)",
			progress:   &DeploymentProgress{JobID: testJobID, State: "timed_out"},
			wantStatus: "timed_out",
			wantError:  "deployment timed_out",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ProgressToJobStatus(tc.progress)
			if got.ID != testJobID {
				t.Errorf("ID = %q, want %q", got.ID, testJobID)
			}
			if got.Type != "deploy" {
				t.Errorf("Type = %q, want the synthesized constant %q", got.Type, "deploy")
			}
			if got.Status != tc.wantStatus {
				t.Errorf("Status = %q, want %q", got.Status, tc.wantStatus)
			}
			if got.Error != tc.wantError {
				t.Errorf("Error = %q, want %q", got.Error, tc.wantError)
			}
			if got.CurrentStep != tc.wantStep {
				t.Errorf("CurrentStep = %q, want %q", got.CurrentStep, tc.wantStep)
			}
			if got.Progress != tc.wantProg {
				t.Errorf("Progress = %q, want %q", got.Progress, tc.wantProg)
			}
		})
	}
}
