package roidauth

import (
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

// registry maps access tokens to the sessions which can prove them.
type registry struct {
	mu      sync.Mutex
	entries map[string]regEntry
}

type regEntry struct {
	key        *Key
	exp        time.Time
	scope      proofScope
	generation string
	hosts      map[*Session][]string
}

type proofScope struct{ issuer, lockPath, person string }

func (s *Session) proofScope() proofScope {
	return proofScope{issuer: s.Issuer, lockPath: s.LockPath, person: s.Person}
}

var defaultRegistry = &registry{}

func (r *registry) add(owner *Session, token string, key *Key, exp time.Time, hosts ...string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.entries == nil {
		r.entries = map[string]regEntry{}
	}
	now, scope, generation := time.Now(), owner.proofScope(), key.Thumbprint()
	for t, e := range r.entries {
		if !now.Before(e.exp) || (e.scope == scope && e.generation != generation) {
			delete(r.entries, t)
		}
	}
	if !now.Before(exp) {
		return
	}
	entry, ok := r.entries[token]
	if !ok || entry.scope != scope || entry.generation != generation || !entry.exp.Equal(exp) {
		entry = regEntry{key: key, exp: exp, scope: scope, generation: generation, hosts: map[*Session][]string{}}
	}
	entry.hosts[owner] = slices.Clone(hosts)
	r.entries[token] = entry
}

func (r *registry) removeOwner(owner *Session) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for token, entry := range r.entries {
		delete(entry.hosts, owner)
		if len(entry.hosts) == 0 {
			delete(r.entries, token)
		}
	}
}

func (r *registry) invalidate(scope proofScope) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for token, entry := range r.entries {
		if entry.scope == scope {
			delete(r.entries, token)
		}
	}
}

func (r *registry) lookup(token, host string) (*Key, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	e, ok := r.entries[token]
	if !ok || host == "" || !time.Now().Before(e.exp) {
		return nil, false
	}
	for _, hosts := range e.hosts {
		if slices.Contains(hosts, host) {
			return e.key, true
		}
	}
	return nil, false
}

// proofTransport adds a fresh access proof to each request that carries
// one of this process's roid access tokens to an allowed host. Every
// command's HTTP calls pass through it, so no call site has to know that
// roid tokens need a proof. A request that already carries a proof keeps
// it.
type proofTransport struct {
	base http.RoundTripper
	reg  *registry
}

func (t *proofTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	auth := req.Header.Get("Authorization")
	if tok, ok := strings.CutPrefix(auth, "Bearer "); ok && strings.HasPrefix(tok, "at_") && req.Header.Get(ProofHeader) == "" {
		if key, ok := t.reg.lookup(tok, req.URL.Host); ok {
			// The proof names this request: its method and URL (FPL321 c5).
			h, err := key.header(purposeAccess, subjectHash(tok), req.Method, req.URL.String(), time.Now())
			if err != nil {
				return nil, err
			}
			req = req.Clone(req.Context())
			req.Header.Set(ProofHeader, h)
		}
	}
	return t.base.RoundTrip(req)
}

var installOnce sync.Once

// InstallProofTransport wraps http.DefaultTransport with the proof
// transport, once per process. Clients built with no Transport of their
// own, which is every client in this CLI, then prove each roid token use.
func InstallProofTransport() {
	installOnce.Do(func() {
		http.DefaultTransport = &proofTransport{base: http.DefaultTransport, reg: defaultRegistry}
	})
}
