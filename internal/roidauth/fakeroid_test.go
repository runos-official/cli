package roidauth

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeRoid speaks the roid wire protocol the CLI uses: the device flow,
// refresh rotation with reuse detection, logout and one protected route.
// It verifies every proof the way roid does, so a proof the CLI gets wrong
// fails here before it reaches a real server.
type fakeRoid struct {
	t   *testing.T
	srv *httptest.Server

	mu         sync.Mutex
	hitMu      sync.Mutex
	jkt        string // the thumbprint the device flow was bound to
	deviceCode string
	userCode   string
	approved   bool
	pendingFor int // polls answered authorization_pending before approval counts
	polls      int
	refresh    map[string]string // refresh token -> family
	spent      map[string]string // spent refresh token -> family
	access     map[string]string // access token -> family
	familyKey  map[string]string // family -> proof key thumbprint
	revoked    map[string]bool   // family -> revoked
	seenProof  map[string]bool
	person     string
	accounts   []string
	refreshes  int
	logouts    int
	accessTTL  int
	answer     http.HandlerFunc // answers /cli/token in place of the service, when set
	api        *httptest.Server // set by splitAPIHost: the host that serves the identity routes
	// conductorGateway makes the fake behave like DEV: the API host goes to conductor, which answers a plain
	// 404 for the rapi routes, and the issuer host serves every route.
	conductorGateway         bool
	allowBothIdentityOrigins bool
	// intercept, when set, answers a request in place of the service and reports that it did.
	intercept func(http.ResponseWriter, *http.Request) bool
	hits      []fakeHit // every request, in order
}

// fakeHit is one request: the origin that received it and the origin the proof on it names.
type fakeHit struct {
	Origin       string
	Method       string
	Path         string
	ProofTarget  string // empty when the request carried no proof
	ProofID      string
	ProofSubject string
	Status       int
}

// answerRenewalsWith puts h in place of the renewal route. nil takes it away.
func (f *fakeRoid) answerRenewalsWith(h http.HandlerFunc) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.answer = h
}

func newFakeRoid(t *testing.T) *fakeRoid {
	f := &fakeRoid{t: t, refresh: map[string]string{}, spent: map[string]string{}, access: map[string]string{},
		familyKey: map[string]string{}, revoked: map[string]bool{}, seenProof: map[string]bool{},
		person: "p_alice", accounts: []string{"acct1"}, accessTTL: 600}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /device/authorize", f.authorize)
	mux.HandleFunc("POST /device/token", f.deviceToken)
	mux.HandleFunc("POST /cli/token", f.cliToken)
	mux.HandleFunc("POST /cli/logout", f.cliLogout)
	mux.HandleFunc("GET /v1/me", f.me)
	mux.HandleFunc("GET /user/accounts", f.userAccounts)
	mux.HandleFunc("POST /v1/accounts/{acct}/clusters/{cluster}/k8s/token", f.k8sToken)
	f.srv = httptest.NewServer(f.recordHits(mux))
	t.Cleanup(f.srv.Close)
	return f
}

// recordHits logs each request with its status and the
// target its proof names.
func (f *fakeRoid) recordHits(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := &statusRecorder{ResponseWriter: w, status: 200}
		f.mu.Lock()
		intercept := f.intercept
		f.mu.Unlock()
		if intercept == nil || !intercept(rec, r) {
			next.ServeHTTP(rec, r)
		}
		h := fakeHit{Origin: f.origin(r), Method: r.Method, Path: r.URL.Path, Status: rec.status}
		if raw, err := base64.RawURLEncoding.DecodeString(r.Header.Get(ProofHeader)); err == nil {
			var p struct{ Target, ID, Subject string }
			if json.Unmarshal(raw, &p) == nil {
				h.ProofTarget = p.Target
				h.ProofID, h.ProofSubject = p.ID, p.Subject
			}
		}
		f.hitMu.Lock()
		f.hits = append(f.hits, h)
		f.hitMu.Unlock()
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) { s.status = code; s.ResponseWriter.WriteHeader(code) }

// hitsAt returns the logged requests that reached origin with pathFrag in their path.
func (f *fakeRoid) hitsAt(origin, pathFrag string) []fakeHit {
	f.hitMu.Lock()
	defer f.hitMu.Unlock()
	var out []fakeHit
	for _, h := range f.hits {
		if h.Origin == origin && strings.Contains(h.Path, pathFrag) {
			out = append(out, h)
		}
	}
	return out
}

// splitDevHosts makes the fake behave like DEV (see conductorGateway) and returns nothing: f.api is the API host.
func (f *fakeRoid) splitDevHosts() {
	f.splitAPIHost()
	f.conductorGateway = true
}

// splitAPIHost makes the fake behave like prod, where the issuer host serves the OIDC routes only and
// the API host serves /v1/me, /user/accounts and the Kubernetes token route (rapi routes in roid's host
// table): the issuer answers 404 not_on_this_host for those three.
func (f *fakeRoid) splitAPIHost() {
	f.api = httptest.NewServer(f.srv.Config.Handler)
	f.t.Cleanup(f.api.Close)
}

// origin is the origin a proof must name for r: the host that received it.
func (f *fakeRoid) origin(r *http.Request) string {
	if f.api != nil && r.Host == strings.TrimPrefix(f.api.URL, "http://") {
		return f.api.URL
	}
	return f.srv.URL
}

// identityHere says whether this host serves the identity routes.
func (f *fakeRoid) identityHere(r *http.Request) bool {
	if f.allowBothIdentityOrigins {
		return true
	}
	if f.conductorGateway {
		return f.origin(r) == f.srv.URL
	}
	return f.api == nil || f.origin(r) == f.api.URL
}

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func shaHex(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

func oauthError(w http.ResponseWriter, status int, code, desc string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": code, "error_description": desc})
}

func writeJSONBody(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// checkProof verifies the X-RunOS-Proof header like roid's proof.Verifier:
// right key, right purpose and subject, fresh, and never seen before.
func (f *fakeRoid) checkProof(r *http.Request, purpose, subject, thumbprint string) bool {
	raw, err := base64.RawURLEncoding.DecodeString(r.Header.Get(ProofHeader))
	if err != nil {
		return false
	}
	var p struct {
		PublicKey []byte
		Purpose   string
		Subject   string
		Method    string
		Target    string
		IssuedAt  int64
		ID        string
		Signature []byte
	}
	if json.Unmarshal(raw, &p) != nil || len(p.PublicKey) != ed25519.PublicKeySize {
		return false
	}
	h := sha256.Sum256(p.PublicKey)
	if base64.RawURLEncoding.EncodeToString(h[:]) != thumbprint || p.Purpose != purpose || p.Subject != subject {
		return false
	}
	// FPL321 c5: the proof names this request: the method and the fake's
	// own origin with the path (roid's issuer origin, never the Host header).
	if p.Method != r.Method || p.Target != f.origin(r)+r.URL.EscapedPath() {
		return false
	}
	msg := "runos-proof-v2\x00" + p.Purpose + "\x00" + p.Subject + "\x00" + p.Method + "\x00" + p.Target +
		"\x00" + strconv.FormatInt(p.IssuedAt, 10) + "\x00" + p.ID
	if !ed25519.Verify(p.PublicKey, []byte(msg), p.Signature) {
		return false
	}
	if d := time.Since(time.Unix(p.IssuedAt, 0)); d > time.Minute || d < -time.Minute {
		return false
	}
	key := thumbprint + "\x00" + p.Target + "\x00" + p.ID
	if p.ID == "" || f.seenProof[key] {
		return false
	}
	f.seenProof[key] = true
	return true
}

func (f *fakeRoid) authorize(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.PostForm.Get("client_id") != ClientID || r.PostForm.Get("dpop_jkt") == "" || r.Header.Get("Authorization") != "" {
		oauthError(w, 400, "invalid_request", "bad device authorization request")
		return
	}
	f.jkt = r.PostForm.Get("dpop_jkt")
	f.deviceCode, f.userCode = "dc_"+randHex(16), "WDJB-MJHT"
	writeJSONBody(w, map[string]any{"device_code": f.deviceCode, "user_code": f.userCode,
		"verification_uri": f.srv.URL + "/device", "verification_uri_complete": f.srv.URL + "/device?user_code=" + f.userCode,
		"expires_in": 600, "interval": 5})
}

func (f *fakeRoid) issueLocked(family string) map[string]any {
	at, rt := "at_"+randHex(16), "rt_"+randHex(16)
	f.access[at], f.refresh[rt] = family, family
	return map[string]any{"access_token": at, "refresh_token": rt, "token_type": "DPoP", "expires_in": f.accessTTL, "credential_id": family}
}

func (f *fakeRoid) deviceToken(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.PostForm.Get("grant_type") != "urn:ietf:params:oauth:grant-type:device_code" || r.PostForm.Get("device_code") != f.deviceCode {
		oauthError(w, 400, "invalid_grant", "unknown device code")
		return
	}
	if !f.checkProof(r, "device-poll", shaHex(f.deviceCode), f.jkt) {
		oauthError(w, 400, "invalid_dpop_proof", "bad proof")
		return
	}
	f.polls++
	if !f.approved || f.polls <= f.pendingFor {
		oauthError(w, 400, "authorization_pending", "")
		return
	}
	f.deviceCode = "" // one use
	family := "fam_" + randHex(4)
	f.familyKey[family] = f.jkt
	writeJSONBody(w, f.issueLocked(family))
}

func (f *fakeRoid) cliToken(w http.ResponseWriter, r *http.Request) {
	var in struct {
		GrantType    string `json:"grant_type"`
		RefreshToken string `json:"refresh_token"`
	}
	if json.NewDecoder(r.Body).Decode(&in) != nil || in.GrantType != "refresh_token" {
		oauthError(w, 400, "unsupported_grant_type", "")
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.answer != nil {
		f.answer(w, r)
		return
	}
	if fam, reused := f.spent[in.RefreshToken]; reused {
		f.revoked[fam] = true
		oauthError(w, 400, "invalid_grant", "refresh token reuse: family revoked")
		return
	}
	fam, ok := f.refresh[in.RefreshToken]
	if !ok || f.revoked[fam] {
		oauthError(w, 400, "invalid_grant", "unknown refresh token")
		return
	}
	if !f.checkProof(r, "refresh", shaHex(in.RefreshToken), f.familyKey[fam]) {
		oauthError(w, 400, "invalid_dpop_proof", "bad proof")
		return
	}
	delete(f.refresh, in.RefreshToken)
	f.spent[in.RefreshToken] = fam
	f.refreshes++
	writeJSONBody(w, f.issueLocked(fam))
}

func (f *fakeRoid) cliLogout(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Token string `json:"token"`
	}
	_ = json.NewDecoder(r.Body).Decode(&in)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.logouts++
	if fam, ok := f.refresh[in.Token]; ok {
		f.revoked[fam] = true
	}
	writeJSONBody(w, map[string]string{"status": "revoked"})
}

// accessFamily checks a bearer access token and its access proof.
func (f *fakeRoid) accessFamily(r *http.Request) (string, bool) {
	at := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	fam, ok := f.access[at]
	if !ok || f.revoked[fam] || !f.checkProof(r, "access", shaHex(at), f.familyKey[fam]) {
		return "", false
	}
	return fam, true
}

func (f *fakeRoid) me(w http.ResponseWriter, r *http.Request) {
	if !f.identityHere(r) {
		http.NotFound(w, r)
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.accessFamily(r); !ok {
		oauthError(w, 401, "invalid_token", "")
		return
	}
	writeJSONBody(w, map[string]any{"person_id": f.person, "credential_class": "cli", "assurance": 1, "method": "password"})
}

// k8sToken is the Kubernetes token route. Like /v1/me it is a rapi route: the issuer host of a split
// deployment refuses it with 404 not_on_this_host, as roid's host table does.
func (f *fakeRoid) k8sToken(w http.ResponseWriter, r *http.Request) {
	if !f.identityHere(r) {
		if f.conductorGateway {
			writeStatusJSON(w, 404, map[string]any{"error": "Not found"}) // conductor does not know the route
			return
		}
		writeStatusJSON(w, 404, map[string]any{"error": map[string]string{"code": "not_found", "reason": "not_on_this_host"}})
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.accessFamily(r); !ok {
		oauthError(w, 401, "invalid_token", "")
		return
	}
	writeJSONBody(w, map[string]any{"token": "jwt.k8s.sig", "expires_at": time.Now().Add(5 * time.Minute).UTC().Format(time.RFC3339), "expires_in": 300})
}

func writeStatusJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (f *fakeRoid) userAccounts(w http.ResponseWriter, r *http.Request) {
	if !f.identityHere(r) {
		http.NotFound(w, r)
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.accessFamily(r); !ok {
		oauthError(w, 401, "invalid_token", "")
		return
	}
	if f.conductorGateway {
		// DEV: roid's own copy of the route, served on the issuer host, lists bare ids.
		writeJSONBody(w, map[string]any{"accounts": f.accounts})
		return
	}
	// The shape of conductor's GET /user/accounts: objects, not bare ids.
	list := make([]map[string]any, 0, len(f.accounts))
	for i, aid := range f.accounts {
		list = append(list, map[string]any{"aid": aid, "name": "Account " + aid, "companyName": "", "accountRole": "admin", "isDefault": i == 0})
	}
	writeJSONBody(w, map[string]any{"accounts": list})
}

func (f *fakeRoid) approve() {
	f.mu.Lock()
	f.approved = true
	f.mu.Unlock()
}
