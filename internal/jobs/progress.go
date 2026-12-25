package jobs

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"unicode"
)

// DeploymentProgress is the minimal runos.deployment-progress.v1
// response from GET /jobs/:jobId/deployment-progress (handbook article
// conductor-api/jobs/get-deployment-progress, story 340/FPL431). It
// carries bound identifiers, states, timings, the published stage enum,
// and, from Conductor's manifest 50.24.0 on, the reason of a failure and
// the custom domains that the deploy removes (FCR 3971). It carries no
// application logs, raw work-item output, job input or other result,
// actor, or credential metadata. An older Conductor sends neither of the
// two, so both are optional. Decoded with an explicit
// allowlist (no catch-all RawBody, unlike JobStatus): any field this
// contract does not name is not a field this CLI should ever display.
type DeploymentProgress struct {
	Version    string          `json:"version"`
	JobID      string          `json:"jobId"`
	AppID      string          `json:"appId"`
	State      string          `json:"state"`
	StartedAt  string          `json:"startedAt"`
	UpdatedAt  string          `json:"updatedAt"`
	FinishedAt *string         `json:"finishedAt"`
	Stages     []ProgressStage `json:"stages"`
	// Failure is set only when the job failed.
	Failure *ProgressFailure `json:"failure"`
	// RemovesDomains is nil until the job checked its changes, and empty
	// when no custom domain goes.
	RemovesDomains []string `json:"removesDomains"`
}

// ProgressFailure is why a deploy failed: a fixed reason code and a
// sentence that Conductor wrote. An error that Conductor does not name
// has the code job.failed.
type ProgressFailure struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// ProgressStage is one entry of DeploymentProgress.Stages. State is the
// same six-value enum as the job's own State; Message is the same
// state spelled from the published stage-message enum
// (pending/started/completed/failed/cancelled/timed_out), never a
// free-text sentence.
type ProgressStage struct {
	ID         string  `json:"id"`
	State      string  `json:"state"`
	StartedAt  *string `json:"startedAt"`
	FinishedAt *string `json:"finishedAt"`
	Message    string  `json:"message"`
}

// isProgressTerminalState mirrors the published state enum's terminal
// members, the same four that JobStatus.IsTerminal knows.
func isProgressTerminalState(state string) bool {
	switch state {
	case "completed", "failed", "cancelled", "timed_out":
		return true
	default:
		return false
	}
}

// IsTerminal reports whether this progress snapshot's job has reached
// a final state.
func (p *DeploymentProgress) IsTerminal() bool {
	return isProgressTerminalState(p.State)
}

// ProgressError is returned by GetDeploymentProgress for a non-2xx
// response. FollowJobProgressFirst branches on StatusCode: on the first
// read a 404 (every target the endpoint hides: a missing job, a job the
// credential did not start, a lineage mismatch, an unresolved app) or a
// 403 (a current permit denied) leaves the general follow to decide;
// every other status, and every refusal after the first read, is final.
type ProgressError struct {
	StatusCode int
	Body       []byte
}

// Error renders the one-liner every caller that only prints gets.
func (e *ProgressError) Error() string {
	return fmt.Sprintf("deployment progress refused (%d): %s", e.StatusCode, string(e.Body))
}

// GetDeploymentProgress reads the sanitized own-deployment progress
// for jobID: GET /jobs/:jobId/deployment-progress. The route carries
// only the job id -- no account, cluster or app segment -- because the
// account, cluster and app are resolved server-side from the job's own
// stored, verified authority binding, never from a client-supplied
// value (story 340/FPL431).
func (s *Service) GetDeploymentProgress(jobID string) (*DeploymentProgress, error) {
	reqURL := fmt.Sprintf("%s/jobs/%s/deployment-progress", s.baseURL, url.PathEscape(jobID))

	status, body, err := s.get(jobID, reqURL, 1024*1024)
	if err != nil {
		return nil, err
	}

	if status >= 400 {
		return nil, &ProgressError{StatusCode: status, Body: body}
	}

	var progress DeploymentProgress
	if err := json.Unmarshal(body, &progress); err != nil {
		return nil, fmt.Errorf("failed to parse response: %w", err)
	}
	// Findings 1328/1391: the endpoint resolves the job entirely from
	// the path segment, so the published contract always echoes that
	// exact job id back. A missing OR a mismatched job id is equally
	// never a legitimate answer to this request -- treat either as a
	// protocol violation rather than trusting it into a caller's local
	// state. (A missing id previously passed this check silently.)
	if progress.JobID != jobID {
		return nil, fmt.Errorf("deployment progress response named job %q, requested %q", progress.JobID, jobID)
	}
	if progress.Failure != nil {
		progress.Failure.Message = plainLine(progress.Failure.Message)
	}
	for i, name := range progress.RemovesDomains {
		progress.RemovesDomains[i] = plainLine(name)
	}
	return &progress, nil
}

// plainLine replaces every control character, so a text of the server
// can neither start a new line nor move the cursor of a terminal.
func plainLine(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' {
			return ' '
		}
		return r
	}, s)
}
