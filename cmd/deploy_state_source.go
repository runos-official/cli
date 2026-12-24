package cmd

import (
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/runos-official/cli/internal/apps"
	"github.com/runos-official/cli/internal/deploy"
)

// deployStateReader serves the app reads of one `runos deploy` (or
// `runos deploy sync`) process from GET .../deploy-state (contract D,
// story 490). A key that holds only the deploy action may make that one
// read and none of the per-reader routes it replaces.
//
// A 404 on deploy-state means the server predates the route (or the app
// is gone). The reader then uses the per-reader routes for the rest of
// the process and says so once on stderr. Every other refusal or
// failure is final, after readAgain gave a short fault the time to pass:
// the caller's gate gets the error and applies its own rule, and no
// per-reader route is tried.
type deployStateReader struct {
	deploySvc *deploy.Service
	// appsSvc serves the 404 fallback of the drift report's reads, which
	// decode through the apps package.
	appsSvc *apps.Service

	// notFound is the 404 that switched the reader to the per-reader
	// routes; nil while deploy-state answers.
	notFound error
}

func newDeployStateReader(svc *deploy.Service, apiURL, token string) *deployStateReader {
	return &deployStateReader{
		deploySvc: svc,
		appsSvc:   apps.NewService(apiURL, token, svc.CID(), svc.AID()),
	}
}

// phase returns a view that reads the state once, on first use. A deploy
// takes one phase before the preparation and one after the upload or the
// follow, because the deploy changes the state in between.
func (r *deployStateReader) phase() *deployStatePhase {
	return &deployStatePhase{
		r:       r,
		states:  map[string]stateAnswer{},
		secrets: map[string]secretAnswer{},
	}
}

type stateAnswer struct {
	st  *deploy.DeployState
	err error
}

type secretAnswer struct {
	read deploy.SecretEnvRead
	err  error
}

// deployStatePhase is one moment of a deploy. It implements
// apps.DiffSource and deploy.SecretEnvSource, so the drift report and
// story 489's secret read take their data from the same answer.
type deployStatePhase struct {
	r       *deployStateReader
	states  map[string]stateAnswer
	secrets map[string]secretAnswer
}

// stateReadWaits are the pauses before the second and the third try of a read
// that failed. No new try starts later than stateReadPatience after the first
// one, so a server that does not answer costs one timeout and not three.
var (
	stateReadWaits    = []time.Duration{time.Second, 2 * time.Second}
	stateReadPatience = 15 * time.Second
)

// readAgain makes a read, and makes it again after a fault that can pass: no
// answer, a 5xx or a 429. Every other status is the server's answer.
func readAgain[T any](read func() (T, error)) (T, error) {
	start := time.Now()
	v, err := read()
	for _, wait := range stateReadWaits {
		if err == nil || !canPass(err) || time.Since(start) > stateReadPatience {
			break
		}
		time.Sleep(wait)
		v, err = read()
	}
	return v, err
}

func canPass(err error) bool {
	status, answered := apiErrorStatusCode(err)
	return !answered || status >= http.StatusInternalServerError || status == http.StatusTooManyRequests
}

// load returns the phase's deploy-state answer for appID. It returns
// (nil, nil) when the reader uses the per-reader routes.
func (p *deployStatePhase) load(appID string) (*deploy.DeployState, error) {
	if p.r.notFound != nil {
		return nil, nil
	}
	if a, ok := p.states[appID]; ok {
		return a.st, a.err
	}
	st, err := readAgain(func() (*deploy.DeployState, error) { return p.r.deploySvc.GetDeployState(appID) })
	if err != nil && isAPINotFound(err) {
		p.r.notFound = err
		fmt.Fprintf(os.Stderr, "Note: the deploy-state read answered 404 for app %s (a server without the route, or no such app yet); using the separate reads.\n", appID)
		return nil, nil
	}
	if status, ok := apiErrorStatusCode(err); ok && status == http.StatusForbidden {
		err = fmt.Errorf("%w (the deploy-state read needs the apps.deploy permission on this app)", err)
	}
	p.states[appID] = stateAnswer{st: st, err: err}
	return st, err
}

// fromPhase reads one value: from the deploy-state answer, or from the
// per-reader route after a 404. An error from deploy-state is returned
// as is and never retried through the per-reader route.
func fromPhase[T any](p *deployStatePhase, appID string, perReader func(string) (T, error), fromState func(*deploy.DeployState) (T, error)) (T, error) {
	st, err := p.load(appID)
	if err != nil {
		var zero T
		return zero, err
	}
	if st == nil {
		return perReader(appID)
	}
	return fromState(st)
}

// GetApp implements apps.DiffSource.
func (p *deployStatePhase) GetApp(appID string) (map[string]any, error) {
	return fromPhase(p, appID, p.r.appsSvc.GetApp, apps.StateApp)
}

// GetAppEnvVars implements apps.DiffSource.
func (p *deployStatePhase) GetAppEnvVars(appID string) (map[string]string, error) {
	return fromPhase(p, appID, p.r.appsSvc.GetAppEnvVars, apps.StateEnvVars)
}

// ListSecretFiles implements apps.DiffSource.
func (p *deployStatePhase) ListSecretFiles(appID string) ([]apps.SecretFileSummary, error) {
	return fromPhase(p, appID, p.r.appsSvc.ListSecretFiles, apps.StateSecretFiles)
}

// ListOverrides implements apps.DiffSource.
func (p *deployStatePhase) ListOverrides(appID string) ([]apps.OverrideSummary, error) {
	return fromPhase(p, appID, p.r.appsSvc.ListOverrides, apps.StateOverrides)
}

// GetAppRequires implements apps.DiffSource.
func (p *deployStatePhase) GetAppRequires(appID string) (map[string]apps.ServiceRequirement, error) {
	return fromPhase(p, appID, p.r.appsSvc.GetAppRequires, apps.StateRequires)
}

// ListCliArchives implements apps.DiffSource and apps.CliArchiveLister.
func (p *deployStatePhase) ListCliArchives(appID string) ([]apps.CliArchive, error) {
	return fromPhase(p, appID, p.r.appsSvc.ListCliArchives, apps.StateCliArchives)
}

// ReadSecretEnv implements apps.DiffSource. The phase makes the secret
// read once; the drift report, the env sync and the secret guard share
// its outcome.
func (p *deployStatePhase) ReadSecretEnv(appID string) (deploy.SecretEnvRead, error) {
	if a, ok := p.secrets[appID]; ok {
		return a.read, a.err
	}
	read, err := deploy.ReadSecretEnv(p, appID)
	p.secrets[appID] = secretAnswer{read: read, err: err}
	return read, err
}

// GetAppSecretEnvVars implements deploy.SecretEnvSource: the one secret
// value read, which deploy-state never answers (contract G).
func (p *deployStatePhase) GetAppSecretEnvVars(appID string) (map[string]string, error) {
	return p.r.deploySvc.GetAppSecretEnvVars(appID)
}

// GetDeployState implements deploy.SecretEnvSource from the phase's
// answer. After a 404 it returns that 404, so ReadSecretEnv reports the
// key names as unavailable.
func (p *deployStatePhase) GetDeployState(appID string) (*deploy.DeployState, error) {
	st, err := p.load(appID)
	if err == nil && st == nil {
		return nil, p.r.notFound
	}
	return st, err
}

// appShow is the app detail the deployType choice and the resource-class
// stamp read.
func (p *deployStatePhase) appShow(appID string) (*deploy.AppShow, error) {
	return fromPhase(p, appID, p.r.deploySvc.GetApp, (*deploy.DeployState).AppShow)
}

// plainEnvVars is the env sync's plain env read.
func (p *deployStatePhase) plainEnvVars(appID string) (map[string]string, error) {
	return fromPhase(p, appID, p.r.deploySvc.GetAppEnvVars, (*deploy.DeployState).PlainEnvVars)
}

// dependencies is the env sync's dependency read.
func (p *deployStatePhase) dependencies(appID string) ([]deploy.AppDependency, error) {
	return fromPhase(p, appID, p.r.deploySvc.GetAppDependencies, (*deploy.DeployState).AppDependencies)
}

// networkAccess is the "App available at" read after a deploy.
func (p *deployStatePhase) networkAccess(appID string) ([]deploy.NetworkAccess, error) {
	return fromPhase(p, appID, p.r.deploySvc.GetNetworkAccess, (*deploy.DeployState).NetworkAccessLinks)
}

// appDomains is the domain-removal gate's read: this app's domains only,
// from deploy-state's domains. Only the 404 fallback reads the
// account-wide list and filters it; that list gives no port.
func (p *deployStatePhase) appDomains(appID string) ([]deploy.StateDomain, error) {
	return fromPhase(p, appID, func(id string) ([]deploy.StateDomain, error) {
		fqdns, err := readAgain(func() ([]string, error) { return p.r.deploySvc.GetAppCustomDomains(id) })
		var domains []deploy.StateDomain
		for _, fqdn := range fqdns {
			domains = append(domains, deploy.StateDomain{Fqdn: fqdn})
		}
		return domains, err
	}, (*deploy.DeployState).CustomDomains)
}

// nodeTags is the node-tag question's read: the names of the tags that the app
// is pinned to on the server.
func (p *deployStatePhase) nodeTags(appID string) ([]string, error) {
	app, err := fromPhase(p, appID, func(id string) (map[string]any, error) {
		return readAgain(func() (map[string]any, error) { return p.r.appsSvc.GetApp(id) })
	}, apps.StateApp)
	return apps.NodeTags(app), err
}

// keepsUnstatedDomains reports whether the server says that this kind of
// deploy (vcs: from a repository, else an upload) keeps the domains that
// runos.yaml says nothing about. An older server does not say it.
func (p *deployStatePhase) keepsUnstatedDomains(appID string, vcs bool) bool {
	st, err := p.load(appID)
	if err != nil || st == nil {
		return false
	}
	if vcs {
		return st.Capabilities.DomainsPreserved
	}
	return st.Capabilities.DomainsPreservedOnUpload
}

// keepsUnstatedNodeTags reports whether the server says that a deploy keeps the
// node tags when runos.yaml has no nodeAffinityTags line (FCR 4108).
func (p *deployStatePhase) keepsUnstatedNodeTags(appID string) bool {
	st, err := p.load(appID)
	return err == nil && st != nil && st.Capabilities.NodeTagsPreserved
}
