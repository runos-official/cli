package deploy

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
)

// NetworkAccess represents a network access entry for an app
type NetworkAccess struct {
	Type string `json:"type"`
	Name string `json:"name"`
	Link string `json:"link"`
}

// GetNetworkAccess fetches network access URLs for an application
func (s *Service) GetNetworkAccess(appID string) ([]NetworkAccess, error) {
	// Endpoint: /:aid/:cid/apps/:id/networkAccess
	reqURL := fmt.Sprintf("%s/%s/%s/apps/%s/networkAccess", s.baseURL, url.PathEscape(s.aid), url.PathEscape(s.cid), url.PathEscape(appID))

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
		return nil, fmt.Errorf("API error (%d): %s", resp.StatusCode, string(body))
	}

	return decodeNetworkAccess(body)
}

// decodeNetworkAccess decodes the network-access list: the body of GET
// .../networkAccess and deploy-state's networkAccess member alike.
func decodeNetworkAccess(body []byte) ([]NetworkAccess, error) {
	var result []NetworkAccess
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("failed to parse response: %w", err)
	}
	return result, nil
}

// AppShow is the subset of GET /apps/:id the deploy command branches on. The
// real response is much larger; we decode only what runos deploy needs to
// pick between the cli- and vcs-deploy paths.
type AppShow struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	DeployType string `json:"deployType"`
	// Resource fields. These come back populated even when the local
	// yaml omits them, because the conductor's resolveRRC synthesises a
	// default class on first deploy. The post-deploy stamp-back uses
	// these to fill in absent local fields so the manifest is self-
	// describing without the user having to run apps_pull manually.
	ResourceRequirementClassID string `json:"resourceRequirementClassId,omitempty"`
	CPURequestMc               int    `json:"cpuRequestMc,omitempty"`
	CPULimitMc                 int    `json:"cpuLimitMc,omitempty"`
	MemoryRequestMb            int    `json:"memoryRequestMb,omitempty"`
	MemoryLimitMb              int    `json:"memoryLimitMb,omitempty"`
}

// GetApp fetches the app details for branching on deployType. Returns the
// raw HTTP error so callers can distinguish 404 from other failures.
func (s *Service) GetApp(appID string) (*AppShow, error) {
	reqURL := fmt.Sprintf("%s/%s/%s/apps/%s", s.baseURL, url.PathEscape(s.aid), url.PathEscape(s.cid), url.PathEscape(appID))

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

	return decodeAppShow(body)
}

// decodeAppShow decodes the app details: the body of GET /apps/:id and
// deploy-state's app member alike.
func decodeAppShow(body []byte) (*AppShow, error) {
	var result AppShow
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("failed to parse response: %w", err)
	}
	return &result, nil
}

// unwrapArrayEnvelopeDeploy mirrors apps.unmarshalListResponse / the
// output-package and dynacmd-package unwrap helpers. Returns the inner
// array bytes when `data` is a single-key object whose value is an
// array; otherwise returns `data` unchanged. Duplicated locally so the
// internal/deploy package doesn't import internal/apps just for this.
func unwrapArrayEnvelopeDeploy(data []byte) []byte {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return data
	}
	var probe map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &probe); err != nil {
		return data
	}
	if len(probe) != 1 {
		return data
	}
	for _, inner := range probe {
		innerTrim := bytes.TrimSpace(inner)
		if len(innerTrim) > 0 && innerTrim[0] == '[' {
			return inner
		}
	}
	return data
}

// AppDependency represents a dependency of an app
type AppDependency struct {
	Type string `json:"type"`
	ID   string `json:"id"`
	Name string `json:"name"`
}

// fetchEnvVarMap is the shared implementation for GET /env-vars and
// /secret-env-vars: an authenticated GET that decodes the response into a
// flat string map.
//
// I26-O: conductor 16.0.0 wrapped the env-vars responses in an
// `{envVars: {...}}` envelope. The CLI accepts both shapes so the
// `runos deploy` pre-sync env merge survives the transition window
// where older clusters still emit the bare map. Mirrors
// `apps.parseEnvVarsResponse`. Duplicating the parser here (rather
// than importing the apps package) keeps the internal/deploy ↔
// internal/apps dependency boundary one-way.
func (s *Service) fetchEnvVarMap(reqURL string) (map[string]string, error) {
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

	return parseEnvVarsResponse(body)
}

// parseEnvVarsResponse mirrors apps.parseEnvVarsResponse: accepts the
// new `{envVars: {...}}` envelope (conductor 16.0.0+) and the legacy
// bare `{KEY: value, ...}` map. See the apps-package copy for the full
// rationale and detection rule. Regression target: I26-O.
func parseEnvVarsResponse(data []byte) (map[string]string, error) {
	if len(data) == 0 {
		return nil, nil
	}
	var envelope struct {
		EnvVars map[string]string `json:"envVars"`
	}
	if err := json.Unmarshal(data, &envelope); err == nil {
		var probe map[string]json.RawMessage
		if perr := json.Unmarshal(data, &probe); perr == nil {
			if _, hasEnvelope := probe["envVars"]; hasEnvelope && len(probe) == 1 {
				if envelope.EnvVars == nil {
					return map[string]string{}, nil
				}
				return envelope.EnvVars, nil
			}
		}
	}
	var bare map[string]string
	if err := json.Unmarshal(data, &bare); err != nil {
		return nil, fmt.Errorf("failed to parse env-vars response: %w", err)
	}
	return bare, nil
}

// GetAppSecretEnvVars fetches the sensitive (Secret-backed) env vars for an
// application. Endpoint: /:aid/:cid/apps/:id/secret-env-vars
func (s *Service) GetAppSecretEnvVars(appID string) (map[string]string, error) {
	reqURL := fmt.Sprintf("%s/%s/%s/apps/%s/secret-env-vars", s.baseURL, url.PathEscape(s.aid), url.PathEscape(s.cid), url.PathEscape(appID))
	return s.fetchEnvVarMap(reqURL)
}

// GetAppEnvVars fetches the plain (ConfigMap-backed) env vars for an
// application. Endpoint: /:aid/:cid/apps/:id/env-vars
func (s *Service) GetAppEnvVars(appID string) (map[string]string, error) {
	reqURL := fmt.Sprintf("%s/%s/%s/apps/%s/env-vars", s.baseURL, url.PathEscape(s.aid), url.PathEscape(s.cid), url.PathEscape(appID))
	return s.fetchEnvVarMap(reqURL)
}

// GetAppDependencies fetches dependencies for an application
func (s *Service) GetAppDependencies(appID string) ([]AppDependency, error) {
	// Endpoint: /:aid/:cid/apps/:id/dependencies
	reqURL := fmt.Sprintf("%s/%s/%s/apps/%s/dependencies", s.baseURL, url.PathEscape(s.aid), url.PathEscape(s.cid), url.PathEscape(appID))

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

	return decodeAppDependencies(body)
}

// decodeAppDependencies decodes the dependency list: the body of GET
// .../dependencies and deploy-state's dependencies member alike.
func decodeAppDependencies(body []byte) ([]AppDependency, error) {
	// I27-AG: conductor 17.7.0's envelope-everywhere migration wrapped
	// `apps/:id/dependencies` in `{dependencies: [...]}` (sibling of the
	// I27-AA / I27-T list-endpoint sweep). Pre-fix the decoder rejected
	// every response with `cannot unmarshal object into Go value of type
	// []deploy.AppDependency`, taking the laptop-deploy dependency-check
	// path offline. Reuse the existing shape-keyed unwrapper so both the
	// legacy bare-array shape and the new envelope round-trip cleanly
	// during the migration window.
	body = unwrapArrayEnvelopeDeploy(body)

	var deps []AppDependency
	if err := json.Unmarshal(body, &deps); err != nil {
		return nil, fmt.Errorf("failed to parse response: %w", err)
	}
	return deps, nil
}
