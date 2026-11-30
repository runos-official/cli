package jobs

import (
	"context"
	"errors"
	"io"
	"net/http"
)

// FollowJobProgressFirst is the one follow rule of every native follow
// entry point: `runos deploy --follow` (both deploy paths), `runos
// follow` and `runos jobs follow` (story 491, ruling S1 as amended on
// question 453). It returns the terminal job status, mapped through
// ProgressToJobStatus when the progress endpoint served the follow.
//
// It reads GET /jobs/:jobId/deployment-progress first:
//   - 200: the progress endpoint serves the whole follow, and every
//     later refusal is final, a later 404 or 403 included.
//   - 404 or 403 on this first read: it runs the general follow (job
//     states, work items, build logs) once, and that answer is final.
//     The progress route answers 404 for a job that the credential did
//     not start, which covers a person's job and a legacy job. The
//     general follow is authorised on its own action, so the server
//     decides whether this credential may read the job that way.
//   - 401, a 5xx or a transport error on the first read: final.
func FollowJobProgressFirst(ctx context.Context, svc *Service, jobID string, w io.Writer) (*JobStatus, error) {
	first, err := svc.GetDeploymentProgress(jobID)
	if err != nil {
		if !generalFollowMayAnswer(err) {
			return nil, err
		}
		return FollowJobWithServiceToWriterResult(ctx, svc, jobID, w)
	}
	last, err := followProgressFrom(ctx, svc, jobID, w, first)
	if last == nil {
		return nil, err
	}
	return ProgressToJobStatus(last), err
}

// generalFollowMayAnswer reports whether a refusal of the FIRST
// progress read leaves the general follow to decide: only a 404 or a
// 403 does.
func generalFollowMayAnswer(err error) bool {
	var pe *ProgressError
	if !errors.As(err, &pe) {
		return false
	}
	return pe.StatusCode == http.StatusNotFound || pe.StatusCode == http.StatusForbidden
}
