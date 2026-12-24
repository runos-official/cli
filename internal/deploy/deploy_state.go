package deploy

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
)

// DeployState is the answer of GET /:aid/:cid/apps/:id/deploy-state
// (contract D, handbook 995). The route is authorised by apps.deploy
// and never carries a secret value. Every member is the INNER value of
// the per-reader route it replaces, so each one is decoded by the same
// decoder as that route's body. A member outside contract D is dropped.
//
// The members other than SecretEnvKeys and Capabilities stay raw here.
// Member returns one of them, and an absent or null member is an error:
// a gate must never read a missing member as empty data.
type DeployState struct {
	App           json.RawMessage `json:"app"`
	EnvVars       json.RawMessage `json:"envVars"`
	SecretFiles   json.RawMessage `json:"secretFiles"`
	Overrides     json.RawMessage `json:"overrides"`
	Requires      json.RawMessage `json:"requires"`
	Dependencies  json.RawMessage `json:"dependencies"`
	CliArchives   json.RawMessage `json:"cliArchives"`
	NetworkAccess json.RawMessage `json:"networkAccess"`
	Domains       json.RawMessage `json:"domains"`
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
	// DomainsPreserved is true when a deploy from a repository keeps the
	// custom domains that the committed runos.yaml says nothing about.
	DomainsPreserved bool `json:"domainsPreserved"`
	// DomainsPreservedOnUpload is the same for an upload (FCR 3972). A
	// server that reports only DomainsPreserved removes them on an upload.
	DomainsPreservedOnUpload bool `json:"domainsPreservedOnUpload"`
	// NodeTagsPreserved is true when a deploy of either kind keeps the node
	// tags of an app whose runos.yaml has no nodeAffinityTags line (FCR 4108).
	// Without it the server removes them. apps sync is not a deploy.
	NodeTagsPreserved bool `json:"nodeTagsPreserved"`
}

// StateDomain is one entry of deploy-state's domains member: a custom
// domain attached to this app only.
type StateDomain struct {
	Fqdn      string  `json:"fqdn"`
	Port      int     `json:"port"`
	Proxied   bool    `json:"proxied"`
	DNSStatus *string `json:"dnsStatus"`
}

// Member returns the raw value of one contract D member by its JSON
// name. It is an error when the answer lacks the member or carries null.
func (s *DeployState) Member(name string) (json.RawMessage, error) {
	members := map[string]json.RawMessage{
		"app": s.App, "envVars": s.EnvVars, "secretFiles": s.SecretFiles,
		"overrides": s.Overrides, "requires": s.Requires, "dependencies": s.Dependencies,
		"cliArchives": s.CliArchives, "networkAccess": s.NetworkAccess, "domains": s.Domains,
	}
	raw, known := members[name]
	if !known {
		return nil, fmt.Errorf("contract D has no deploy-state member %q", name)
	}
	if len(bytes.TrimSpace(raw)) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return nil, fmt.Errorf("the deploy-state answer has no %s member", name)
	}
	return raw, nil
}

// AppShow decodes the app member as GET /apps/:id is decoded.
func (s *DeployState) AppShow() (*AppShow, error) {
	raw, err := s.Member("app")
	if err != nil {
		return nil, err
	}
	return decodeAppShow(raw)
}

// PlainEnvVars decodes the envVars member as GET .../env-vars is decoded.
func (s *DeployState) PlainEnvVars() (map[string]string, error) {
	raw, err := s.Member("envVars")
	if err != nil {
		return nil, err
	}
	return parseEnvVarsResponse(raw)
}

// AppDependencies decodes the dependencies member as GET
// .../dependencies is decoded.
func (s *DeployState) AppDependencies() ([]AppDependency, error) {
	raw, err := s.Member("dependencies")
	if err != nil {
		return nil, err
	}
	return decodeAppDependencies(raw)
}

// NetworkAccessLinks decodes the networkAccess member as GET
// .../networkAccess is decoded.
func (s *DeployState) NetworkAccessLinks() ([]NetworkAccess, error) {
	raw, err := s.Member("networkAccess")
	if err != nil {
		return nil, err
	}
	return decodeNetworkAccess(raw)
}

// CustomDomains returns this app's custom domains from the domains
// member, each name once. The server answers this app's rows only; the
// CLI applies no filter of its own.
func (s *DeployState) CustomDomains() ([]StateDomain, error) {
	raw, err := s.Member("domains")
	if err != nil {
		return nil, err
	}
	var domains []StateDomain
	if err := json.Unmarshal(raw, &domains); err != nil {
		return nil, fmt.Errorf("failed to parse deploy-state domains: %w", err)
	}
	seen := map[string]bool{"": true}
	var out []StateDomain
	for _, d := range domains {
		if !seen[d.Fqdn] {
			seen[d.Fqdn] = true
			out = append(out, d)
		}
	}
	return out, nil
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
