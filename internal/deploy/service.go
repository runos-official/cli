// Package deploy handles application deployment including archive creation and upload.
package deploy

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/runos-official/cli/internal/api"
)

// Service handles deployment-related API calls
type Service struct {
	baseURL    string
	httpClient *http.Client
	token      string
	cid        string
	aid        string
}

// APIError is returned by the deploy service's GET methods when the
// conductor responds with a non-2xx status. Callers that need to
// branch on the status code (e.g. suppressing a 404 warning when the
// AppDocument hasn't been minted yet on first deploy) errors.As to
// reach the typed value. The Error() string format is identical to
// the historic plain-error shape so callers that only print get the
// same message.
type APIError struct {
	StatusCode int
	Body       []byte
}

// Error renders the same one-liner the historic GET methods emitted.
func (e *APIError) Error() string {
	return fmt.Sprintf("API error (%d): %s", e.StatusCode, string(e.Body))
}

// PrepareResponse is the response from the prepare-cli-deployment endpoint.
//
// CliUploadID is the same identifier that GET /:aid/:cid/apps/:id/cli-archives
// uses to key archives, and is what `prepare-cli-pull` accepts. The CLI
// records it in the per-app sidecar (.runos-source-version) right after a
// successful upload, so future deploys can detect upstream archives that
// have appeared since this one. JobID is the orchestrating deploy job (used
// by --follow polling); the two ids are conceptually different even when
// they happen to share a value.
type PrepareResponse struct {
	JobID       string               `json:"jobId"`
	OSID        string               `json:"osid"`
	AppID       string               `json:"appId"`
	UploadURL   string               `json:"uploadUrl"`
	Token       string               `json:"token"`
	ExpiresAt   string               `json:"expiresAt"`
	CliUploadID string               `json:"cliUploadId,omitempty"`
	Services    []ProvisionedService `json:"services,omitempty"`
	// Advisory warnings from conductor (e.g. a nodeAffinityTags pin that
	// currently matches zero nodes). Printed after the deploy kicks off;
	// never blocks it.
	Warnings []string `json:"warnings,omitempty"`
}

// Redacted returns a copy of resp with the single-use upload bearer
// and the signed upload URL cleared. By the time a caller prints this
// response (cmd/deploy.go's --json envelope, printed only after
// UploadTarball has already consumed both), neither has any further
// legitimate use; the plan's upload section is explicit that the
// bearer must never reach an error, log, JSON response, or persisted
// file after that, and finding 1330 established that a signed upload
// URL can itself carry a secret (a presigned object-storage query
// string, or a path-embedded single-use id) and must be held to the
// same rule. Every other field is kept verbatim: ids, timings and
// warnings are not secrets.
func (resp *PrepareResponse) Redacted() PrepareResponse {
	out := *resp
	out.Token = ""
	out.UploadURL = ""
	return out
}

// ProvisionedService represents a service that will be provisioned for an app dependency
type ProvisionedService struct {
	Alias string `json:"alias"`
	ID    string `json:"id"`
	Type  string `json:"type"`
	IsNew bool   `json:"isNew"`
}

// NewService creates a new deployment service
func NewService(baseURL, token, cid, aid string) *Service {
	return &Service{
		baseURL: baseURL,
		httpClient: &http.Client{
			Timeout:   60 * time.Second,
			Transport: api.NewTransport(),
		},
		token: token,
		cid:   cid,
		aid:   aid,
	}
}

// CID returns the cluster ID this Service is bound to.
func (s *Service) CID() string { return s.cid }

// AID returns the account ID this Service is bound to.
func (s *Service) AID() string { return s.aid }

// PrepareDeployment calls the broad, cluster-scoped prepare-cli-deployment
// endpoint. This route can create a brand-new app, so it stays the only
// path for a first-time CLI deploy (deployConfig.ID == ""). For a
// deployConfig that already names an app, callers should prefer
// PrepareExistingAppDeployment: see that method's doc for why (story
// 346, D1).
func (s *Service) PrepareDeployment(config *DeployConfig) (*PrepareResponse, error) {
	// Endpoint: /:aid/:cid/prepare-cli-deployment (camelCase alias still works)
	reqURL := fmt.Sprintf("%s/%s/%s/prepare-cli-deployment", s.baseURL, url.PathEscape(s.aid), url.PathEscape(s.cid))
	return s.postPrepareDeployment(reqURL, config)
}

// postPrepareDeployment is the shared POST + decode for both
// prepare-cli-deployment routes (broad cluster-scoped and app-scoped):
// identical runos.yaml-shaped request body and PrepareResponse shape,
// differing only in URL.
func (s *Service) postPrepareDeployment(reqURL string, config *DeployConfig) (*PrepareResponse, error) {
	jsonBody, err := json.Marshal(config)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal config: %w", err)
	}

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

	var result PrepareResponse
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("failed to parse response: %w", err)
	}

	return &result, nil
}

// UploadTarball uploads the gzipped tarball to the cluster agent.
//
// Finding 225: uploadURL is validated before any request is made (no
// protocol downgrade below the conductor's own scheme, http(s)-only,
// well-formed), and the request is sent with redirects disabled. The
// upload bearer is single-use and scoped to this exact URL; following
// a 3xx would resend it to a URL the conductor never issued it for.
func (s *Service) UploadTarball(uploadURL string, uploadToken string, data io.Reader) error {
	if err := validateUploadURL(s.baseURL, uploadURL); err != nil {
		return fmt.Errorf("refusing upload: %w", err)
	}

	// If uploadURL is relative, prepend the base URL
	fullURL := uploadURL
	if len(uploadURL) > 0 && uploadURL[0] == '/' {
		fullURL = s.baseURL + uploadURL
	}

	req, err := http.NewRequest(http.MethodPost, fullURL, data)
	if err != nil {
		return fmt.Errorf("failed to create upload request: %s", redactUploadURL(err.Error(), fullURL))
	}

	req.Header.Set("Content-Type", "application/gzip")
	req.Header.Set("Authorization", "Bearer "+uploadToken)

	client := &http.Client{
		Timeout:   s.httpClient.Timeout,
		Transport: api.NewTransport(),
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := api.ForTarget(client, s.baseURL, fullURL).Do(req)
	if err != nil {
		// Finding 1330: *url.Error (what http.Client returns on a
		// transport failure) formats as `Post "<url>": <cause>`, and a
		// signed upload URL can itself carry a secret in its query
		// string. Strip the exact URL this request used before it
		// reaches a log, an error chain, or --json output.
		return fmt.Errorf("upload request failed: %s", redactUploadURL(err.Error(), fullURL))
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 10*1024*1024))
	if err != nil {
		return fmt.Errorf("failed to read upload response: %w", err)
	}

	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return fmt.Errorf("upload refused a redirect (%d); the single-use upload bearer was not resent to another URL", resp.StatusCode)
	}

	if resp.StatusCode >= 400 {
		// Finding 1329: typed, not a bare string, so --json (via
		// emitJSONError's deploy.APIError branch) preserves the
		// conductor's machine-readable `code` instead of dropping it
		// into a human sentence.
		return &APIError{StatusCode: resp.StatusCode, Body: body}
	}

	return nil
}

// redactUploadURL removes every occurrence of uploadURL from msg. Used
// on the two UploadTarball transport error paths, whose underlying
// *url.Error / net errors format the exact request URL verbatim into
// their message, which a signed, single-use upload URL must never
// reach (finding 1330).
func redactUploadURL(msg, uploadURL string) string {
	if uploadURL == "" {
		return msg
	}
	return strings.ReplaceAll(msg, uploadURL, "<upload-url-redacted>")
}

// AppInfo represents an application from the apps list
type AppInfo struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Port       int    `json:"port"`
	DeployType string `json:"deployType"`
}

// VCSDeployResponse is what POST /apps/:id/deploy returns (202 + jobId).
type VCSDeployResponse struct {
	JobID string `json:"jobId"`
}

// BuildOnlyResponse is what POST /apps/:id/build returns (202 + jobId).
// The conductor's app.build orchestration is async; the CLI follows the
// job via the standard jobs endpoints for build progress + final
// imageTag/skippedBecauseCached/durationMs (foreman objective 43).
type BuildOnlyResponse struct {
	JobID string `json:"jobId"`
}

// DeployVCS triggers a VCS deploy at the given commit sha. The conductor
// pulls source from the app's linked GitHub/GitLab integration, reconciles
// runos.yaml + runos.service.*.yaml from the committed tree, builds (when
// not already in Harbor), patches the deployment, and watches rollout.
//
// configPath is the repo-relative location of the runos.yaml the cluster
// agent should read on this deploy. Empty string means "use whatever the
// AppDocument has stored" (CI mode without a yaml on disk). Non-empty
// values are persisted to the AppDocument so subsequent deploys inherit
// them — the yaml is the source of truth for its own repo location.
//
// buildArgsCli carries the CLI `--build-arg KEY=VALUE` flag entries
// (already parsed + validated by internal/buildargs.Parse). Conductor
// merges these with the yaml `buildArgs:` map (which it reads from the
// committed yaml at <sha>, since the VCS path never sends the yaml
// inline) using CLI > yaml precedence. Nil/empty drops the field from
// the wire body so the conductor's back-compat path is exercised for
// argless deploys.
func (s *Service) DeployVCS(appID, sha, configPath string, buildArgsCli []BuildArgCliEntry) (*VCSDeployResponse, error) {
	reqURL := fmt.Sprintf("%s/%s/%s/apps/%s/deploy", s.baseURL, url.PathEscape(s.aid), url.PathEscape(s.cid), url.PathEscape(appID))

	// The deploy body is a mixed-type object: `sha` and `configPath` are
	// strings, `buildArgsCli` is a structured list. `map[string]any` lets
	// the legacy two-field shape stay byte-equivalent (omitempty on the
	// buildArgsCli branch keeps the wire body identical to today when
	// the user hasn't passed --build-arg).
	bodyMap := map[string]any{"sha": sha}
	if configPath != "" {
		bodyMap["configPath"] = configPath
	}
	if len(buildArgsCli) > 0 {
		bodyMap["buildArgsCli"] = buildArgsCli
	}
	jsonBody, err := json.Marshal(bodyMap)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request: %w", err)
	}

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

	// I27-Z: return a typed *APIError so callers' --json error path
	// (cmd/apps_pull.go:emitJSONError) can flatten the conductor body
	// into the outer envelope instead of double-encoding it as a
	// quoted string inside `{error: "...API error (400): {\"error\":..."}`.
	if resp.StatusCode >= 400 {
		return nil, &APIError{StatusCode: resp.StatusCode, Body: body}
	}

	var result VCSDeployResponse
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("failed to parse response: %w", err)
	}
	// Finding 1391: a 2xx with no jobId is not a usable acceptance --
	// there is nothing to follow and nothing to attribute the
	// deployment to. Refuse before the caller reports success or
	// starts a follow.
	if result.JobID == "" {
		return nil, fmt.Errorf("VCS deploy response did not name a job")
	}
	return &result, nil
}

// BuildOnly triggers a standalone build via POST /apps/:id/build. The
// conductor's app.build orchestration builds + pushes the SHA-keyed
// image to Harbor and stops: no rollout, no command run (foreman
// objective 43, story 73). Body shape mirrors DeployVCS so the
// argless wire body stays identical when --build-arg is not used.
//
// Returns a typed *APIError on non-2xx so callers can branch on 400 /
// 404 / 409 without string-matching the conductor body.
func (s *Service) BuildOnly(appID, sha, configPath string, buildArgsCli []BuildArgCliEntry) (*BuildOnlyResponse, error) {
	reqURL := fmt.Sprintf("%s/%s/%s/apps/%s/build", s.baseURL, url.PathEscape(s.aid), url.PathEscape(s.cid), url.PathEscape(appID))

	bodyMap := map[string]any{"sha": sha}
	if configPath != "" {
		bodyMap["configPath"] = configPath
	}
	if len(buildArgsCli) > 0 {
		bodyMap["buildArgsCli"] = buildArgsCli
	}
	jsonBody, err := json.Marshal(bodyMap)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request: %w", err)
	}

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

	var result BuildOnlyResponse
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("failed to parse response: %w", err)
	}
	return &result, nil
}

// RunResponse is what POST /apps/:id/run returns (202 + jobId, osid).
// The orchestration is async; the CLI then follows the job via the
// standard jobs endpoints to stream logs and read the final exit code
// from jobs.result.
type RunResponse struct {
	JobID string `json:"jobId"`
	OSID  string `json:"osid"`
}

// Run triggers a one-off `runos run` against a VCS-deployed app. The
// conductor preflights deployType=vcs, ensures the image@SHA exists in
// Harbor (build-on-demand short-circuit), applies the app's namespace
// env/secrets if missing, dispatches a one-shot Kubernetes Job via the
// cluster agent with the given command + timeout, and persists an audit
// record. Returns 202 + jobId + osid; the orchestration is async.
//
// timeoutSeconds=0 lets the conductor pick its default (1800s as of
// MANIFEST_VERSION 28.14.0); positive values are forwarded verbatim and
// surfaced as activeDeadlineSeconds on the Job. Conductor caps at 7200s
// and rejects malformed values; the CLI lets the server own those
// limits so this surface stays in lockstep with the API contract.
//
// Returns a typed *APIError on non-2xx so callers can branch on 409
// (already in flight) and 400 (non-VCS app, malformed body) without
// string-matching the message body.
func (s *Service) Run(appID, sha string, command []string, timeoutSeconds int) (*RunResponse, error) {
	reqURL := fmt.Sprintf("%s/%s/%s/apps/%s/run", s.baseURL, url.PathEscape(s.aid), url.PathEscape(s.cid), url.PathEscape(appID))

	bodyMap := map[string]any{
		"sha":     sha,
		"command": command,
	}
	if timeoutSeconds > 0 {
		bodyMap["timeoutSeconds"] = timeoutSeconds
	}
	jsonBody, err := json.Marshal(bodyMap)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request: %w", err)
	}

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

	var result RunResponse
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("failed to parse response: %w", err)
	}
	return &result, nil
}

// FindAppByName searches for an app by name in the cluster
func (s *Service) FindAppByName(appName string) (*AppInfo, error) {
	// Endpoint: /:aid/:cid/apps
	reqURL := fmt.Sprintf("%s/%s/%s/apps", s.baseURL, url.PathEscape(s.aid), url.PathEscape(s.cid))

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

	// I26-O / I26-U: conductor 16.0.0 wrapped /apps in an `{apps: [...]}`
	// envelope. Accept both the new envelope and the legacy bare array
	// during the rollout window.
	body = unwrapArrayEnvelopeDeploy(body)
	var apps []AppInfo
	if err := json.Unmarshal(body, &apps); err != nil {
		return nil, fmt.Errorf("failed to parse response: %w", err)
	}

	for _, app := range apps {
		if app.Name == appName {
			return &app, nil
		}
	}

	return nil, nil // Not found
}
