package deploy

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// Domain mirrors the `/:aid/domains` list-entry shape (manifest
// `domains/list`). Only the fields the domain-removal gate consumes
// are typed; anything else is left in the raw response unparsed.
type Domain struct {
	ID               string `json:"id"`
	Fqdn             string `json:"fqdn"`
	TargetIngressURL string `json:"targetIngressUrl"`
}

// GetAccountDomains fetches the account-wide custom-domain list. The
// endpoint isn't cluster- or app-scoped; callers filter by
// targetIngressUrl when they need a per-app view.
func (s *Service) GetAccountDomains() ([]Domain, error) {
	reqURL := fmt.Sprintf("%s/%s/domains", s.baseURL, url.PathEscape(s.aid))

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
		// Typed, like every other GET in this file (finding 1435): the
		// domain-removal gate's caller needs the status code to decide
		// whether a scoped-mode hint applies to this refusal.
		return nil, &APIError{StatusCode: resp.StatusCode, Body: body}
	}

	result, err := parseAccountDomainsResponse(body)
	if err != nil {
		return nil, err
	}
	return result, nil
}

// parseAccountDomainsResponse handles both the legacy bare-array
// (`[{...}, ...]`) and the iter-27 envelope (`{domains: [...]}`) shapes
// of the `/:aid/domains` response. Pre-fix the deploy domain-removal
// gate hard-coded the bare-array branch and every deploy printed
// "Warning: domain-removal gate skipped (fetch failed: ...)" because
// conductor migrated to the envelope shape, silently disabling the
// confirmation. Pure helper so the regression test exercises both
// shapes plus the malformed-input case without spinning up a server.
// Issue 70.
func parseAccountDomainsResponse(body []byte) ([]Domain, error) {
	var direct []Domain
	if err := json.Unmarshal(body, &direct); err == nil {
		return direct, nil
	}
	var envelope struct {
		Domains []Domain `json:"domains"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return nil, fmt.Errorf("failed to parse response: %w", err)
	}
	return envelope.Domains, nil
}

// GetAppCustomDomains returns the deduplicated set of user-supplied
// custom-domain fqdns currently attached to the named app. Sources
// from the account-wide /:aid/domains endpoint and filters by
// targetIngressUrl matching the app's K8s service name `app-<id>`.
//
// Used by the pre-deploy domain-removal gate (I2-4e) to identify
// which server-side fqdns the next deploy would remove if the local
// yaml's `domain:` / `servicePortMappings[].domains` no longer
// references them. Empty list when the app has no custom domains
// attached.
//
// Regression history (TEST_LOG.md):
//   - I2-4e (round 3): originally sourced from /:aid/:cid/apps/:id/
//     network-access. Worked initially.
//   - I2-4e” (round 5): tightened filter to drop IN_CLUSTER and
//     *.svc.cluster.local entries, since the original filter let K8s
//     internal service DNS through.
//   - I2-4e”' (round 6, this commit): switched source endpoint to
//     /:aid/domains. The network-access endpoint never includes
//     user custom domains (only RUNOS_PUBLIC_<port> + IN_CLUSTER_<port>),
//     so round-5's tightened filter went from "too many entries" to
//     "zero entries even on real removals." domains/list IS the
//     authoritative custom-domain register.
func (s *Service) GetAppCustomDomains(appID string) ([]string, error) {
	if appID == "" {
		return nil, nil
	}
	domains, err := s.GetAccountDomains()
	if err != nil {
		return nil, err
	}
	osid := "app-" + appID
	var fqdns []string
	for _, d := range domains {
		if targetIngressMatchesOSID(d.TargetIngressURL, osid) {
			fqdns = append(fqdns, d.Fqdn)
		}
	}
	return uniqueFqdns(fqdns), nil
}

// uniqueFqdns drops empty and repeated names and keeps the first order.
// The domain-removal gate reads the app's names through it from either
// source: the account list or deploy-state's domains.
func uniqueFqdns(fqdns []string) []string {
	seen := make(map[string]struct{})
	var out []string
	for _, f := range fqdns {
		if f == "" {
			continue
		}
		if _, ok := seen[f]; ok {
			continue
		}
		seen[f] = struct{}{}
		out = append(out, f)
	}
	return out
}

// targetIngressMatchesOSID reports whether a domain's
// targetIngressUrl references the K8s service named `osid` (which is
// the conductor's `app-<id>` convention). Matches when osid appears
// as a delimited token, so `app-appid2` matches in
// `http://app-appid2.app-appid2.svc.cluster.local:3000` AND
// `https://app-appid2-3000.mycluster2.aid.dev.runos.xyz` but does NOT match
// in `app-hmx9oa-3000...` (different app whose id starts with the
// same prefix).
//
// Token boundaries are characters K8s / URL syntax allows next to a
// hostname segment: `.`, `-`, `:`, `/`, or end-of-string. Conductor's
// targetIngressUrl format is opaque to the CLI by design, so the
// match is structural rather than format-specific.
func targetIngressMatchesOSID(target, osid string) bool {
	if target == "" || osid == "" {
		return false
	}
	idx := 0
	for {
		hit := strings.Index(target[idx:], osid)
		if hit < 0 {
			return false
		}
		hit += idx
		end := hit + len(osid)
		// Right boundary: osid must end at a non-alphanumeric.
		if end < len(target) {
			c := target[end]
			if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') {
				idx = end
				continue
			}
		}
		// Left boundary: avoid `xapp-appid2` matching `app-appid2`.
		if hit > 0 {
			c := target[hit-1]
			if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') {
				idx = end
				continue
			}
		}
		return true
	}
}

// hostFromLink extracts the host portion of a URL (strips scheme and
// any path / query / port). Returns the input unchanged if URL parsing
// fails — the caller treats the result as an opaque fqdn either way.
func hostFromLink(link string) string {
	u, err := url.Parse(link)
	if err != nil || u == nil {
		return link
	}
	host := u.Hostname()
	if host == "" {
		return link
	}
	return host
}
