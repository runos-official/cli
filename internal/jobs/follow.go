package jobs

import (
	"context"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/runos-official/cli/internal/config"
)

// pollInterval is the delay between follow polls. A var (not a const)
// so tests can shorten it instead of sleeping for real; production
// code never reassigns it.
var pollInterval = 1 * time.Second

// FollowJobToWriter polls a job until completion with the signed-in
// service, emitting one line per state change to w instead of os.Stdout,
// and returns the final API response. Callers that want job progress on
// stderr (typical: --json mode, where stdout is reserved for the final
// JSON envelope) pass os.Stderr here. The terminal state line is still
// emitted to w before the function returns. Suitable for CI and LLM
// consumers; no terminal escape codes, no spinners, no repaints. The
// follow ends after 30 minutes, or sooner when ctx ends.
func FollowJobToWriter(ctx context.Context, jobID string, w io.Writer) (*JobStatus, error) {
	return FollowJobToWriterIf(ctx, jobID, w, nil)
}

// FollowJobToWriterIf follows as FollowJobToWriter does, after allow accepts the saved config
// that the follow signs in with. A refusal of allow is returned as it is, and nothing is sent.
// A nil allow accepts every config.
func FollowJobToWriterIf(ctx context.Context, jobID string, w io.Writer, allow func(*config.Config) error) (*JobStatus, error) {
	svc, err := newServiceIf(allow)
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()

	return FollowJobWithServiceToWriterResult(ctx, svc, jobID, w)
}

// FollowJobWithService polls a job using the provided Service until it
// reaches a terminal state, emitting deltas via EmitFollowDeltas to
// os.Stdout. Use FollowJobWithServiceToWriter when you need to control
// the destination (e.g. --json mode → stderr).
//
// Returns nil on terminal "completed", a non-nil error on terminal
// "failed", "cancelled" or "timed_out" (containing the job's error message). The terminal state
// line itself is emitted before this function returns. Teardown jobs
// end with their current outcomes and later-read commands.
func FollowJobWithService(ctx context.Context, svc *Service, jobID string) error {
	return FollowJobWithServiceToWriter(ctx, svc, jobID, os.Stdout)
}

// FollowJobWithServiceToWriter is the writer-parameterised variant of
// FollowJobWithService. All other behaviour matches.
func FollowJobWithServiceToWriter(ctx context.Context, svc *Service, jobID string, w io.Writer) error {
	_, err := FollowJobWithServiceToWriterResult(ctx, svc, jobID, w)
	return err
}

// FollowJobWithServiceToWriterResult returns the final API response.
func FollowJobWithServiceToWriterResult(ctx context.Context, svc *Service, jobID string, w io.Writer) (*JobStatus, error) {
	state := NewFollowState()
	var last *JobStatus

	for {
		select {
		case <-ctx.Done():
			return last, fmt.Errorf("job follow cancelled: %w", ctx.Err())
		default:
		}

		job, err := svc.GetStatus(jobID)
		if err != nil {
			return nil, err
		}
		last = job

		items, err := svc.GetWorkItems(jobID)
		if err != nil {
			return last, err
		}

		EmitFollowDeltasWithLogs(w, svc, jobID, job, items.WorkItems, state)

		if job.IsTerminal() {
			if job.Status == "failed" {
				return job, fmt.Errorf("job failed: %s", job.Error)
			}
			if job.Status == "cancelled" {
				return job, fmt.Errorf("job cancelled: %s", job.Error)
			}
			if job.Status == "timed_out" {
				return job, fmt.Errorf("job timed out: %s", job.Error)
			}
			return job, nil
		}

		time.Sleep(pollInterval)
	}
}
