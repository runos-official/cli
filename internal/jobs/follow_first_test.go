package jobs

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// progressBody is one runos.deployment-progress.v1 answer for testJobID.
func progressBody(state string) string {
	return `{"version":"runos.deployment-progress.v1","jobId":"` + testJobID + `","appId":"app01","state":"` + state +
		`","startedAt":"2026-01-01T00:00:00Z","updatedAt":"2026-01-01T00:00:01Z","stages":[{"id":"build","state":"` + state + `","message":"` + state + `"}]}`
}

// TestFollowJobProgressFirst_Table is the follow rule of story 491
// (criterion 5, ruling S1 as amended on question 453). progress lists
// the status of each progress read in order (200 answers "running"
// until the last 200, which answers "completed"). general is the status
// of the general job read (0: 200).
func TestFollowJobProgressFirst_Table(t *testing.T) {
	cases := []struct {
		name         string
		progress     []int
		general      int
		wantErr      bool
		wantStatus   int // the refusal status the error carries, 0 for none
		wantProgress int // progress reads
		wantGeneral  bool
	}{
		{name: "first read 404 falls back to the general follow", progress: []int{404}, wantProgress: 1, wantGeneral: true},
		{name: "first read 403 falls back to the general follow", progress: []int{403}, wantProgress: 1, wantGeneral: true},
		{name: "first read 404, general refuses 403: final", progress: []int{404}, general: 403, wantErr: true, wantProgress: 1, wantGeneral: true},
		{name: "first read 403, general refuses 404: final", progress: []int{403}, general: 404, wantErr: true, wantProgress: 1, wantGeneral: true},
		{name: "first read 401 is final", progress: []int{401}, wantErr: true, wantStatus: 401, wantProgress: 1},
		{name: "first read 500 is final", progress: []int{500}, wantErr: true, wantStatus: 500, wantProgress: 1},
		{name: "first read 503 is final", progress: []int{503}, wantErr: true, wantStatus: 503, wantProgress: 1},
		{name: "200 then 404 is final", progress: []int{200, 404}, wantErr: true, wantStatus: 404, wantProgress: 2},
		{name: "200 then 403 is final", progress: []int{200, 403}, wantErr: true, wantStatus: 403, wantProgress: 2},
		{name: "200 then 503 is final", progress: []int{200, 503}, wantErr: true, wantStatus: 503, wantProgress: 2},
		{name: "progress serves the whole follow", progress: []int{200, 200}, wantProgress: 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			log := &pathLog{}
			reads := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				log.record(r.URL.Path)
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case "/jobs/" + testJobID + "/deployment-progress":
					i := reads
					reads++
					if i >= len(tc.progress) {
						t.Errorf("progress read %d after the planned %d", i+1, len(tc.progress))
						i = len(tc.progress) - 1
					}
					if tc.progress[i] != http.StatusOK {
						w.WriteHeader(tc.progress[i])
						w.Write([]byte(`{"error":"refused"}`))
						return
					}
					state := "running"
					if i == len(tc.progress)-1 {
						state = "completed"
					}
					w.Write([]byte(progressBody(state)))
				case "/jobs/" + testJobID:
					if tc.general != 0 {
						w.WriteHeader(tc.general)
						w.Write([]byte(`{"error":"general refused"}`))
						return
					}
					w.Write([]byte(`{"id":"` + testJobID + `","status":"completed"}`))
				case "/jobs/" + testJobID + "/workitems":
					w.Write([]byte(`{"workItems":[]}`))
				default:
					t.Errorf("unexpected request %s", r.URL.Path)
					http.NotFound(w, r)
				}
			}))
			t.Cleanup(srv.Close)
			orig := pollInterval
			pollInterval = time.Millisecond
			t.Cleanup(func() { pollInterval = orig })

			svc := &Service{baseURL: srv.URL, httpClient: srv.Client(), token: "t"}
			var out bytes.Buffer
			final, err := FollowJobProgressFirst(context.Background(), svc, testJobID, &out)
			if tc.wantErr != (err != nil) {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
			if tc.wantStatus != 0 {
				var pe *ProgressError
				if !errors.As(err, &pe) || pe.StatusCode != tc.wantStatus {
					t.Errorf("err = %v, want a progress refusal with status %d", err, tc.wantStatus)
				}
			}
			if got := log.count("/jobs/" + testJobID + "/deployment-progress"); got != tc.wantProgress {
				t.Errorf("progress reads = %d, want %d; paths %v", got, tc.wantProgress, log.paths)
			}
			generalReads := log.count("/jobs/" + testJobID)
			if tc.wantGeneral && generalReads != 1 {
				t.Errorf("general job reads = %d, want exactly 1; paths %v", generalReads, log.paths)
			}
			if !tc.wantGeneral && log.any(isLegacyJobRoute) {
				t.Errorf("the general follow was tried after a final refusal; paths %v", log.paths)
			}
			if err == nil && (final == nil || final.Status != "completed") {
				t.Errorf("final = %+v, want a completed status", final)
			}
		})
	}
}

// TestFollowJobProgressFirst_TransportErrorIsFinal: a first read that
// never gets an answer is final; the general follow is not tried.
func TestFollowJobProgressFirst_TransportErrorIsFinal(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	url := srv.URL
	srv.Close()
	svc := &Service{baseURL: url, httpClient: http.DefaultClient, token: "t"}
	var out bytes.Buffer
	_, err := FollowJobProgressFirst(context.Background(), svc, testJobID, &out)
	if err == nil || !strings.Contains(err.Error(), "request failed") {
		t.Fatalf("err = %v, want the transport failure", err)
	}
	var pe *ProgressError
	if errors.As(err, &pe) {
		t.Errorf("a transport failure must not read as a progress refusal: %v", err)
	}
}

// TestFollowJobProgressFirst_ProgressMapsToJobStatus: a progress-served
// follow returns the same JobStatus shape the --json document prints.
func TestFollowJobProgressFirst_ProgressMapsToJobStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(progressBody("failed")))
	}))
	t.Cleanup(srv.Close)
	svc := &Service{baseURL: srv.URL, httpClient: srv.Client(), token: "t"}
	var out bytes.Buffer
	final, err := FollowJobProgressFirst(context.Background(), svc, testJobID, &out)
	if err == nil {
		t.Fatal("a failed job must return an error")
	}
	if final == nil || final.ID != testJobID || final.Type != "deploy" || final.Status != "failed" {
		t.Errorf("final = %+v, want the ProgressToJobStatus mapping", final)
	}
}

// TestFollowJobProgressFirst_PersonJobGolden is story 491 test 5
// (criterion 6): a person's job, whose first progress read answers 404
// or 403, prints exactly what the general follow printed before this
// story: job states, work items and build-log lines.
func TestFollowJobProgressFirst_PersonJobGolden(t *testing.T) {
	if *updateFollowGolden {
		t.Skip("the golden file is written from the general follow only")
	}
	for _, status := range []int{http.StatusNotFound, http.StatusForbidden} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			p := &personJobServer{progressStatus: status}
			svc := newPersonJobService(t, p)
			var out bytes.Buffer
			if _, err := FollowJobProgressFirst(context.Background(), svc, testJobID, &out); err != nil {
				t.Fatalf("follow: %v", err)
			}
			compareFollowGolden(t, out.String())
			if got := p.seen()[0]; got != "/jobs/"+testJobID+"/deployment-progress" {
				t.Errorf("first request = %s, want the progress read", got)
			}
		})
	}
}
