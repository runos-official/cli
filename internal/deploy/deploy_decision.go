package deploy

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
)

// DeployDecision is the answer of the app's preparation route to a
// decide-only request (FPL646 contract C): the decision and every
// change, and nothing written on the server. Raw is the body as
// received, for --json.
type DeployDecision struct {
	Decision string   `json:"decision"`
	Changes  []Change `json:"changes"`
	// Notes says what a decide-only answer did not check.
	Notes []string        `json:"notes"`
	Raw   json.RawMessage `json:"-"`
}

// prepareRequestBody is the one body builder of both preparation
// requests: the marshalled config, plus `decideOnly: true` for a dry
// run. The member is spliced in after the config's own members, so the
// two bodies cannot differ in anything else.
func prepareRequestBody(config *DeployConfig, decideOnly bool) ([]byte, error) {
	body, err := json.Marshal(config)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal config: %w", err)
	}
	if !decideOnly {
		return body, nil
	}
	// DeployConfig always carries `app`, so the object is never empty.
	if len(body) < 2 || body[len(body)-1] != '}' || bytes.Equal(body, []byte("{}")) {
		return nil, fmt.Errorf("failed to build the dry-run body: unexpected config shape")
	}
	out := make([]byte, 0, len(body)+len(`,"decideOnly":true`))
	out = append(out, body[:len(body)-1]...)
	out = append(out, `,"decideOnly":true}`...)
	return out, nil
}

// postPrepareBody posts a preparation body and returns the answer's
// body. A status of 400 or above is returned as *APIError.
func (s *Service) postPrepareBody(reqURL string, jsonBody []byte) ([]byte, error) {
	req, err := http.NewRequest(http.MethodPost, reqURL, bytes.NewReader(jsonBody))
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+s.token)
	req.Header.Set("Content-Type", "application/json")

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 10*1024*1024))
	if err != nil {
		return nil, fmt.Errorf("failed to read response: %w", err)
	}
	if resp.StatusCode >= 400 {
		return nil, &APIError{StatusCode: resp.StatusCode, Body: body}
	}
	return body, nil
}

// DecideExistingAppDeployment sends the real deploy's body plus
// `decideOnly: true` to the app's preparation route, POST
// /:aid/:cid/apps/:id/prepare-cli-deployment, and returns the server's
// decision. The caller sends it only when deploy-state reports
// capabilities.decideOnly, because a server without the member would
// perform a real preparation.
//
// An answer that is not a decision is an error, never a success: a
// body without a known decision, or one that carries a job, a token or
// an upload URL (a real preparation). A 403 deploy.changes_refused is
// returned as *ChangesRefusedError, and any other status of 400 or
// above as *APIError.
func (s *Service) DecideExistingAppDeployment(appID string, config *DeployConfig) (*DeployDecision, error) {
	jsonBody, err := prepareRequestBody(config, true)
	if err != nil {
		return nil, err
	}
	reqURL := fmt.Sprintf("%s/%s/%s/apps/%s/prepare-cli-deployment", s.baseURL, url.PathEscape(s.aid), url.PathEscape(s.cid), url.PathEscape(appID))
	body, err := s.postPrepareBody(reqURL, jsonBody)
	if err != nil {
		if refused := changesRefused(err); refused != nil {
			return nil, refused
		}
		return nil, err
	}

	var real struct {
		JobID     string `json:"jobId"`
		Token     string `json:"token"`
		UploadURL string `json:"uploadUrl"`
	}
	var decision DeployDecision
	if err := json.Unmarshal(body, &decision); err != nil {
		return nil, fmt.Errorf("failed to parse the dry-run answer: %w", err)
	}
	_ = json.Unmarshal(body, &real)
	if real.JobID != "" || real.Token != "" || real.UploadURL != "" {
		job := real.JobID
		if job == "" {
			job = "no id given"
		}
		return nil, fmt.Errorf("the server answered the dry run with a real preparation (job %s): it ignored decideOnly. Nothing was uploaded, so the prepared deployment expires unused", job)
	}
	if decision.Decision != "permit" && decision.Decision != "refuse" {
		return nil, fmt.Errorf("the server's answer to the dry run has no decision (permit or refuse)")
	}
	decision.Raw = json.RawMessage(body)
	return &decision, nil
}
