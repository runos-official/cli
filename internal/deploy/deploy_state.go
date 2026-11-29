package deploy

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
)

// DeployState is the part of GET /:aid/:cid/apps/:id/deploy-state
// (contract D) that the CLI reads. The route is authorised by
// apps.deploy and never carries a secret value. Only the members a
// caller needs are decoded; add a member here when a caller reads it.
type DeployState struct {
	// SecretEnvKeys is nil when the answer lacks the member.
	SecretEnvKeys *SecretEnvKeys     `json:"secretEnvKeys"`
	Capabilities  DeployCapabilities `json:"capabilities"`
}

// SecretEnvKeys lists the names (never the values) of the app's secret
// env vars. PlatformInjectedKeys is the subset that the platform
// injects from linked services; the rest are user-set.
type SecretEnvKeys struct {
	Keys                 []string `json:"keys"`
	PlatformInjectedKeys []string `json:"platformInjectedKeys"`
}

// DeployCapabilities states what this server's deploy routes support.
// A missing member decodes as false, which is the contract's reading.
type DeployCapabilities struct {
	DecideOnly bool `json:"decideOnly"`
	// EnvPreserved is true when a deploy keeps the env vars (plain and
	// secret) that its body omits.
	EnvPreserved bool `json:"envPreserved"`
}

// GetDeployState reads the app's deploy state. A status of 400 or above
// is returned as *APIError.
func (s *Service) GetDeployState(appID string) (*DeployState, error) {
	reqURL := fmt.Sprintf("%s/%s/%s/apps/%s/deploy-state", s.baseURL, url.PathEscape(s.aid), url.PathEscape(s.cid), url.PathEscape(appID))
	req, err := http.NewRequest(http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+s.token)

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

	var state DeployState
	if err := json.Unmarshal(body, &state); err != nil {
		return nil, fmt.Errorf("failed to parse deploy-state response: %w", err)
	}
	return &state, nil
}
