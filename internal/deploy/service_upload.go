package deploy

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// PrepareExistingAppDeployment calls the CLI-deployment preparation
// route of one existing app (story 337, FPL428; handbook article
// conductor-api/apps-management/post-apps-prepare-cli-deployment):
// POST /:aid/:cid/apps/:id/prepare-cli-deployment. Same runos.yaml-shaped
// request body and PrepareResponse shape as the broad, cluster-scoped
// PrepareDeployment, but bound to an EXISTING app in the path: it never
// creates an app and never provisions cluster-wide build configuration.
// Which changes it may apply is the server's decision for the calling
// credential.
//
// runos deploy calls this route whenever the local config names an app
// (deployConfig.ID != ""), and never falls back from a refusal on this
// route to the broad one (story 491, ruling S2). The broad
// PrepareDeployment serves only a deploy that names no app.
func (s *Service) PrepareExistingAppDeployment(appID string, config *DeployConfig) (*PrepareResponse, error) {
	reqURL := fmt.Sprintf("%s/%s/%s/apps/%s/prepare-cli-deployment", s.baseURL, url.PathEscape(s.aid), url.PathEscape(s.cid), url.PathEscape(appID))
	return s.postPrepareDeployment(reqURL, config)
}

// ExplainAppPrepareRefusal recognizes the documented refusal shapes of
// an app's own preparation route (handbook article
// conductor-api/apps-management/post-apps-prepare-cli-deployment, "992")
// and appends an actionable hint after the server's own text, instead of
// leaving the caller with only a bare API error (findings 1352, 1408).
// The refusal is final either way: runos deploy never retries it through
// the broad route.
//
// A 403 deploy.changes_refused (FPL646 contract C) becomes
// *ChangesRefusedError, whose text lists every refused change with the
// Console label and action id of its permission.
//
// The hints state only what the refusal code says. Which changes a
// credential may make (link, create, resize) is the server's decision
// and can differ per credential, so no hint states a rule about a kind
// of credential.
//
// Finding 1408: the route answers 400 with no machine-readable code both
// when runos.yaml has a malformed field and when the cluster's build
// configuration (the `buildkit` ConfigMap/Secret) has never been
// provisioned. This function cannot tell which one occurred, so it names
// both and the admin command that resolves the provisioning one.
func ExplainAppPrepareRefusal(err error) error {
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		return err
	}
	if refused := changesRefused(apiErr); refused != nil {
		return refused
	}
	var body struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(apiErr.Body, &body)
	switch {
	case apiErr.StatusCode == 400 && body.Code == "":
		return fmt.Errorf("%w (either runos.yaml has a malformed field, or this cluster's build configuration was never provisioned -- redeploying an existing app never provisions it; an account administrator must run `runos clusters configure-for-deployment` or `runos clusters ensure-deployment-ready` first)", err)
	case body.Code == "authz.cannot_provision", body.Code == "authz.not_a_dependency":
		return fmt.Errorf("%w (this credential may not create or link that service for this app; create or link it with a credential that may, then add its id to runos.yaml's requires block)", err)
	case body.Code == "authz.cannot_reconfigure":
		return fmt.Errorf("%w (this credential may not resize or reconfigure a linked service's class or config; make that change with a credential that may)", err)
	case body.Code == "authz.conflicting_target":
		return fmt.Errorf("%w (the request named a different account, cluster or app than the one this credential is deploying)", err)
	default:
		return err
	}
}

// ValidatePreparedTarget refuses a preparation response that does not
// match the target this request named, that is missing a field
// handbook 992 guarantees, or that is already past its own expiry,
// BEFORE any local state is written or the archive is touched (FPL441
// "Immutable target" / "CLI upload"; story 346, findings 1328, 1354
// and 1391). wantAppID is the app id the CLI already knows locally
// (deployConfig.ID); empty means this was a new-app request, which
// has no prior app to compare against (osid alone identifies a
// brand-new app) but still requires every other published field.
//
// Finding 1391: the first cut of this function accepted a MISSING
// appId or expiry as silently fine, when the published contract
// guarantees both on every accepted request; only a genuine mismatch
// or a parseable-but-past expiry refused. Missing required fields now
// refuse exactly like a mismatched one.
func ValidatePreparedTarget(wantAppID string, resp *PrepareResponse) error {
	if resp == nil {
		return fmt.Errorf("preparation returned no response")
	}
	if wantAppID != "" {
		if resp.AppID == "" {
			return fmt.Errorf("preparation response did not name an app; this deploy requested app %q", wantAppID)
		}
		if resp.AppID != wantAppID {
			return fmt.Errorf("preparation response named app %q, this deploy requested app %q", resp.AppID, wantAppID)
		}
	} else if resp.AppID == "" && resp.OSID == "" {
		return fmt.Errorf("preparation response named neither an app id nor an osid")
	}
	if resp.JobID == "" {
		return fmt.Errorf("preparation response did not name a job")
	}
	if resp.UploadURL == "" {
		return fmt.Errorf("preparation response did not name an upload destination")
	}
	if resp.Token == "" {
		return fmt.Errorf("preparation response did not name an upload token")
	}
	if resp.ExpiresAt == "" {
		return fmt.Errorf("preparation response did not name an expiry")
	}
	expiresAt, err := time.Parse(time.RFC3339, resp.ExpiresAt)
	if err != nil {
		return fmt.Errorf("preparation response has a malformed expiry %q: %w", resp.ExpiresAt, err)
	}
	if !time.Now().Before(expiresAt) {
		return fmt.Errorf("preparation response already expired at %s", resp.ExpiresAt)
	}
	return nil
}

// validateUploadURL rejects an upload URL that would downgrade the
// transport below the conductor's own scheme, or that isn't a
// well-formed http(s) URL. Mirrors apps.Service.validateDownloadURL
// (same finding family, the upload direction: finding 225). The
// upload request carries the single-use upload bearer, so it never
// goes to a plaintext endpoint when the conductor is on https.
//
// The host is NOT checked: the contract lets the server name an upload
// host of its own, so any https host passes (FCR 2607).
//
// A root-relative path ("/upload/...") is accepted without further
// checks: UploadTarball resolves it against s.baseURL, so it inherits
// the conductor's own scheme and host by construction.
//
// No error names the URL: a signed upload URL can hold a secret.
func validateUploadURL(baseURL, uploadURL string) error {
	if uploadURL == "" {
		return fmt.Errorf("upload URL is empty")
	}
	if strings.HasPrefix(uploadURL, "/") {
		return nil
	}
	target, err := url.Parse(uploadURL)
	if err != nil {
		return errors.New("upload URL is not a valid URL")
	}
	if target.Host == "" {
		return errors.New("upload URL is neither an absolute URL nor a root-relative path")
	}
	if target.Scheme != "http" && target.Scheme != "https" {
		return fmt.Errorf("upload URL scheme %q is not http(s)", target.Scheme)
	}
	base, err := url.Parse(baseURL)
	if err != nil {
		// Should never happen: baseURL came from config and was already
		// used on every other API call. Defend anyway.
		return fmt.Errorf("base URL is not a valid URL: %w", err)
	}
	if base.Scheme == "https" && target.Scheme == "http" {
		return fmt.Errorf("upload URL scheme %q does not match conductor scheme %q (refusing protocol downgrade)", target.Scheme, base.Scheme)
	}
	return nil
}
