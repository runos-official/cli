package cmd

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/runos-official/cli/internal/config"
	"github.com/runos-official/cli/internal/deploy"
)

// worldAppID is the app every deploy-state world test deploys.
const worldAppID = "ab123"

// Route kinds of stateWorld. Each request the fake sees is recorded under
// one kind, so a test can count or forbid a route by name.
const (
	routeApp           = "app"
	routeEnvVars       = "env-vars"
	routeSecretEnvVars = "secret-env-vars"
	routeSecretEnvKeys = "secret-env-keys"
	routeSecretFiles   = "secret-files"
	routeOverrides     = "overrides"
	routeRequires      = "requires"
	routeDependencies  = "dependencies"
	routeCliArchives   = "cli-archives"
	routeNetworkAccess = "network-access"
	routeDomains       = "account-domains"
	routeDeployState   = "deploy-state"
	routePrepare       = "prepare"
	routeUpload        = "upload"
	routeJobs          = "jobs"
	routeProgress      = "deployment-progress"
	routeAppsList      = "apps-list"
	routeVCSDeploy     = "vcs-deploy"
	routeOther         = "other"
)

// perReaderRoutes are the reads that deploy-state replaces (story 490).
// A key holding only the deploy action is refused on every one of them.
var perReaderRoutes = []string{
	routeApp, routeEnvVars, routeSecretFiles, routeOverrides, routeRequires,
	routeDependencies, routeCliArchives, routeNetworkAccess, routeDomains,
}

// stateWorld is one app's server state, served two ways: by the
// per-reader routes and by GET .../deploy-state (contract D). Both are
// built from the same members, so a test can serve one state through
// either path and compare what the CLI prints.
type stateWorld struct {
	t *testing.T

	app           map[string]any
	envVars       map[string]string
	secretEnvVars map[string]string
	secretKeys    []string
	injectedKeys  []string
	secretFiles   []map[string]any
	overrides     []map[string]any
	requires      map[string]any
	dependencies  []map[string]any
	cliArchives   map[string]any
	networkAccess []map[string]any
	// accountDomains is the account-wide GET /:aid/domains list; it can
	// hold other apps' rows. appDomains is deploy-state's `domains`.
	accountDomains []map[string]any
	appDomains     []map[string]any
	capabilities   map[string]any

	// status answers a route kind with this status instead of its body.
	// -1 closes the connection. stateStatus does the same for
	// deploy-state; 0 serves the body.
	status      map[string]int
	stateStatus int
	// stateFaults is how many deploy-state reads answer 500 before the
	// server answers again.
	stateFaults int

	// progress is the status of each GET /jobs/job-1/deployment-progress
	// read in order; the last entry repeats. Empty answers 404, as for a
	// job a person started. A 200 answers "running" until the last entry,
	// which answers "completed".
	progress []int
	// progressEnd is the last progress state (default completed), and
	// progressMore further JSON members of every 200, with a leading comma.
	progressEnd  string
	progressMore string
	// jobStatus answers the general GET /jobs/job-1 read; 0 serves it.
	jobStatus     int
	progressReads int

	mu    sync.Mutex
	kinds []string
	paths []string
	// prepareBodies holds the body of every preparation request.
	prepareBodies []string

	// decideBody answers a preparation request whose body carries
	// decideOnly (contract C); nil answers it as a real preparation.
	decideBody []byte
	// refusedBody answers a preparation request without decideOnly
	// with a 403 and this body; nil answers 200 with a job.
	refusedBody []byte
	// onPrepare runs before the answer to a preparation request, with the
	// directory of the deploy.
	onPrepare func(dir string)
	dir       string
}

// newStateWorld returns the world the golden tests use: one CLI app with
// a linked database, plain and secret env, a secret file, an override, a
// custom domain, a public endpoint and two archives. Another app's
// domain sits in the same account.
func newStateWorld(t *testing.T) *stateWorld {
	waits := stateReadWaits
	stateReadWaits = []time.Duration{0, 0}
	t.Cleanup(func() { stateReadWaits = waits })
	return &stateWorld{
		t: t,
		app: map[string]any{
			"id": worldAppID, "osid": "app-" + worldAppID, "name": "demo", "deployType": "cli",
			"replicas":                   1,
			"resourceRequirementClassId": "app.sl1.beff",
			"healthCheckPath":            "/healthz",
			"servicePortMappings": []any{
				map[string]any{"port": 3000, "standardHttps": true},
			},
		},
		envVars:       map[string]string{"LOG_LEVEL": "info", "FEATURE_X": "on"},
		secretEnvVars: map[string]string{"API_TOKEN": "server-token", "DATABASE_URL": "postgres://db"},
		secretKeys:    []string{"API_TOKEN"},
		injectedKeys:  []string{"DATABASE_URL"},
		secretFiles: []map[string]any{
			{"filename": "cert.pem", "mountPath": "/etc/certs", "md5": "0cc175b9c0f1b6a831c399e269772661"},
		},
		overrides: []map[string]any{
			{"id": "ov1", "name": "patch", "enabled": true, "data": "a2luZDogQ29uZmlnTWFwCg=="},
		},
		requires: map[string]any{
			"db": map[string]any{"id": "pg1", "type": "postgresql", "env": map[string]string{"DATABASE_URL": "uri"}},
		},
		dependencies: []map[string]any{{"type": "postgresql", "id": "pg1", "name": "db"}},
		cliArchives: map[string]any{
			"cid": "k1", "appId": worldAppID, "appName": "demo",
			"archives": []any{
				map[string]any{"cliUploadId": "up-1", "pushTime": "2026-01-01T00:00:00Z", "buildStatus": "success"},
				map[string]any{"cliUploadId": "up-2", "pushTime": "2026-01-02T00:00:00Z", "buildStatus": "success"},
			},
			"currentCliUploadId": "up-2",
		},
		networkAccess: []map[string]any{
			{"type": "IN_CLUSTER_3000", "name": "in-cluster", "link": "http://app-ab123.app-ab123.svc.cluster.local:3000"},
			{"type": "RUNOS_PUBLIC_3000", "name": "public", "link": "https://demo.example.com"},
		},
		accountDomains: []map[string]any{
			{"id": "d1", "fqdn": "old.example.com", "targetIngressUrl": "http://app-ab123.app-ab123.svc.cluster.local:3000"},
			{"id": "d2", "fqdn": "other-app.example.org", "targetIngressUrl": "http://app-zz999.app-zz999.svc.cluster.local:3000"},
		},
		appDomains: []map[string]any{
			{"fqdn": "old.example.com", "port": 3000, "proxied": false, "dnsStatus": "active"},
		},
		capabilities: map[string]any{"decideOnly": false, "envPreserved": false},
		status:       map[string]int{},
	}
}

// deployStateBody is contract D for this world: eleven members, each the
// INNER value of the per-reader route.
func (w *stateWorld) deployStateBody() []byte {
	m := map[string]any{
		"app":           w.app,
		"envVars":       w.envVars,
		"secretEnvKeys": map[string]any{"keys": w.secretKeys, "platformInjectedKeys": w.injectedKeys},
		"secretFiles":   w.secretFiles,
		"overrides":     w.overrides,
		"requires":      w.requires,
		"dependencies":  w.dependencies,
		"cliArchives":   w.cliArchives,
		"networkAccess": w.networkAccess,
		"domains":       w.appDomains,
	}
	// A nil capabilities leaves the member out, as an older server does.
	if w.capabilities != nil {
		m["capabilities"] = w.capabilities
	}
	b, err := json.Marshal(m)
	if err != nil {
		w.t.Fatalf("marshal deploy-state: %v", err)
	}
	return b
}

// kindOf names the route of an API path.
func kindOf(p string) string {
	appBase := "/acc1/k1/apps/" + worldAppID
	switch {
	case p == "/acc1/domains":
		return routeDomains
	case p == "/upload":
		return routeUpload
	case strings.HasPrefix(p, "/jobs/") && strings.HasSuffix(p, "/deployment-progress"):
		return routeProgress
	case strings.HasPrefix(p, "/jobs/"):
		return routeJobs
	case isPrepareRoute(p):
		return routePrepare
	case p == "/acc1/k1/apps":
		return routeAppsList
	case p == appBase:
		return routeApp
	}
	if !strings.HasPrefix(p, appBase+"/") {
		return routeOther
	}
	switch strings.TrimPrefix(p, appBase+"/") {
	case "env-vars":
		return routeEnvVars
	case "secret-env-vars":
		return routeSecretEnvVars
	case "secret-env-keys":
		return routeSecretEnvKeys
	case "secret-files":
		return routeSecretFiles
	case "overrides":
		return routeOverrides
	case "requires":
		return routeRequires
	case "dependencies":
		return routeDependencies
	case "cli-archives":
		return routeCliArchives
	case "networkAccess", "network-access":
		return routeNetworkAccess
	case "deploy-state":
		return routeDeployState
	case "deploy":
		return routeVCSDeploy
	}
	return routeOther
}

// jobIDOf returns the job id segment of a /jobs/<id>/... path.
func jobIDOf(p string) string {
	id, _, _ := strings.Cut(strings.TrimPrefix(p, "/jobs/"), "/")
	return id
}

// nextProgressStatus returns the status of the next progress read, and
// whether it is the last planned read.
func (w *stateWorld) nextProgressStatus() (int, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.progress) == 0 {
		return http.StatusNotFound, true
	}
	i := w.progressReads
	if i >= len(w.progress) {
		i = len(w.progress) - 1
	}
	w.progressReads++
	return w.progress[i], i == len(w.progress)-1
}

// nextStateStatus returns the status of the next deploy-state read.
func (w *stateWorld) nextStateStatus() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.stateFaults > 0 {
		w.stateFaults--
		return http.StatusInternalServerError
	}
	return w.stateStatus
}

// order returns the route kinds in the order the fake saw them.
func (w *stateWorld) order() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]string(nil), w.kinds...)
}

// requests returns "METHOD path" for every request, in order.
func (w *stateWorld) requests() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]string(nil), w.paths...)
}

func (w *stateWorld) count(kind string) int {
	w.mu.Lock()
	defer w.mu.Unlock()
	n := 0
	for _, k := range w.kinds {
		if k == kind {
			n++
		}
	}
	return n
}

// refusePerReaders answers every per-reader route with status.
func (w *stateWorld) refusePerReaders(status int) {
	for _, k := range perReaderRoutes {
		w.status[k] = status
	}
}

func (w *stateWorld) serve() *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		kind := kindOf(r.URL.Path)
		w.mu.Lock()
		w.kinds = append(w.kinds, kind)
		w.paths = append(w.paths, r.Method+" "+r.URL.Path)
		w.mu.Unlock()
		rw.Header().Set("Content-Type", "application/json")

		status := w.status[kind]
		switch kind {
		case routeDeployState:
			status = w.nextStateStatus()
		case routeProgress:
			var last bool
			status, last = w.nextProgressStatus()
			if status == http.StatusOK {
				state := "running"
				if last {
					state = "completed"
					if w.progressEnd != "" {
						state = w.progressEnd
					}
				}
				rw.Write([]byte(`{"version":"runos.deployment-progress.v1","jobId":"` + jobIDOf(r.URL.Path) + `","appId":"` + worldAppID + `","state":"` + state + `","stages":[]` + w.progressMore + `}`))
				return
			}
		case routeJobs:
			if !strings.HasSuffix(r.URL.Path, "/workitems") {
				status = w.jobStatus
			}
		}
		if status == -1 {
			closeConn(rw)
			return
		}
		if status != 0 && status != http.StatusOK {
			rw.WriteHeader(status)
			rw.Write([]byte(`{"error":"refused by the fake"}`))
			return
		}

		write := func(v any) {
			if err := json.NewEncoder(rw).Encode(v); err != nil {
				w.t.Errorf("encode %s: %v", kind, err)
			}
		}
		switch kind {
		case routeApp:
			write(w.app)
		case routeEnvVars:
			write(map[string]any{"envVars": w.envVars})
		case routeSecretEnvVars:
			write(map[string]any{"envVars": w.secretEnvVars})
		case routeSecretFiles:
			write(map[string]any{"files": w.secretFiles})
		case routeOverrides:
			write(map[string]any{"overrides": w.overrides})
		case routeRequires:
			write(w.requires)
		case routeDependencies:
			write(map[string]any{"dependencies": w.dependencies})
		case routeCliArchives:
			write(w.cliArchives)
		case routeNetworkAccess:
			write(w.networkAccess)
		case routeDomains:
			write(map[string]any{"domains": w.accountDomains})
		case routeDeployState:
			rw.Write(w.deployStateBody())
		case routePrepare:
			body, _ := io.ReadAll(r.Body)
			w.mu.Lock()
			w.prepareBodies = append(w.prepareBodies, string(body))
			w.mu.Unlock()
			if w.decideBody != nil && strings.Contains(string(body), `"decideOnly":true`) {
				rw.Write(w.decideBody)
				return
			}
			if w.onPrepare != nil {
				w.onPrepare(w.dir)
			}
			if w.refusedBody != nil {
				rw.WriteHeader(http.StatusForbidden)
				rw.Write(w.refusedBody)
				return
			}
			write(map[string]any{
				"jobId": "job-1", "appId": worldAppID, "osid": "app-" + worldAppID,
				"uploadUrl": "/upload", "token": "upload-tok", "expiresAt": "2099-01-01T00:00:00Z",
				"cliUploadId": "up-3",
			})
		case routeUpload:
			rw.WriteHeader(http.StatusOK)
		case routeVCSDeploy:
			io.Copy(io.Discard, r.Body)
			rw.WriteHeader(http.StatusAccepted)
			write(map[string]any{"jobId": "job-1"})
		case routeJobs:
			if strings.HasSuffix(r.URL.Path, "/workitems") {
				write(map[string]any{"workItems": []any{}})
				return
			}
			write(map[string]any{"id": jobIDOf(r.URL.Path), "status": "completed"})
		default:
			rw.WriteHeader(http.StatusNotFound)
			rw.Write([]byte(`{"error":"no such route in the fake"}`))
		}
	}))
	w.t.Cleanup(srv.Close)
	return srv
}

// testStatePhase is a fresh deploy-state phase over svc's server, for a
// unit test of one gate or of the env sync.
func testStatePhase(svc *deploy.Service, apiURL string) *deployStatePhase {
	return newDeployStateReader(svc, apiURL, "tok").phase()
}

// testConfigPhase builds the phase from a CLI config as runDeploy does.
func testConfigPhase(cfg *config.Config, token, cid string) *deployStatePhase {
	svc := deploy.NewService(cfg.GetAPIURL(), token, cid, cfg.AccountID)
	return newDeployStateReader(svc, cfg.GetAPIURL(), token).phase()
}

// olderServerDeployState answers 404 on deploy-state, as a Conductor
// without the route does, and reports whether it answered. A fake that
// models only the per-reader routes calls it first, so its test runs the
// gate through the 404 fallback.
func olderServerDeployState(w http.ResponseWriter, r *http.Request) bool {
	if !strings.HasSuffix(r.URL.Path, "/deploy-state") {
		return false
	}
	http.NotFound(w, r)
	return true
}
