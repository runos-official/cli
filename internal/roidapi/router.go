package roidapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"

	"github.com/runos-official/cli/internal/api"
	"github.com/runos-official/cli/internal/config"
)

// Router sends the requests for routes that only rapi serves (the access API and the Kubernetes token
// route) to the right one of RunOS's two hosts without asking the person which.
//
// The two hosts differ by environment. On PROD rapi fronts the API host, and roid's own sign-in host
// answers those routes with 404 not_on_this_host. On DEV the API host goes to conductor, which answers
// 404 for them, and roid's own host serves every route because no front service is named. So a rapi-only
// route is sent to the gateway (the API URL) first. A 404 means "not served here", and the same request
// is then sent once to the issuer. Any other answer, including 401, 403, 409 and 5xx, is final and is
// never retried: those come from a host that knows the route.
//
// Security. Both addresses come from the CLI's configuration (config.AuthIssuer, and the API URL that
// RUNOS_API_URL may replace) when the Router is built. Nothing in an answer (status, body, header,
// redirect) can name a host, so a 404 from an unexpected server cannot make the CLI send credentials to a
// host that is neither the configured API URL nor the configured issuer. Both hosts are RunOS's own and the
// bearer is already sent to either: the session lists both in its proof hosts. The retry is a new HTTP
// request. The proof transport adds a proof to each request for the URL it goes to, so the retry carries a
// proof that names the second origin (RFC 9449 htu), and the proof sent to the first host is never reused.
// A 404 means the route did nothing on that host, so resending a write is safe.
type Router struct {
	gateway, issuer string
	gw, is          *api.Client
}

// NewRouter builds a Router for the API URL (gateway) and the sign-in issuer. Both are trimmed of a
// trailing slash. An empty gateway means one host, the issuer.
func NewRouter(gateway, issuer string) *Router {
	gateway, issuer = strings.TrimRight(gateway, "/"), strings.TrimRight(issuer, "/")
	if gateway == "" {
		gateway = issuer
	}
	r := &Router{gateway: gateway, issuer: issuer, gw: api.NewClient(gateway)}
	r.is = r.gw
	if !r.single() {
		r.is = api.NewClient(issuer)
	}
	return r
}

// RouterFor builds the Router for the environment in cfg: the gateway is the API URL (RUNOS_API_URL
// overrides it) and the issuer is the sign-in host. It refuses an environment that has no identity service.
func RouterFor(cfg *config.Config) (*Router, error) {
	gateway, err := GatewayURL(cfg)
	if err != nil {
		return nil, err
	}
	issuer, _ := BaseURL(cfg)
	return NewRouter(gateway, issuer), nil
}

// single reports whether the two addresses are the same host, so there is nowhere to retry.
func (r *Router) single() bool {
	return strings.EqualFold(r.gateway, r.issuer)
}

// preferred remembers, for the life of the process, which host answered a rapi route last, keyed by the
// pair of configured addresses. Two Routers built for the same pair in one run share it.
var preferred sync.Map // key string -> bool (true: the issuer is tried first)

func (r *Router) key() string { return strings.ToLower(r.gateway) + "\x00" + strings.ToLower(r.issuer) }

func (r *Router) issuerFirst() bool {
	v, _ := preferred.Load(r.key())
	b, _ := v.(bool)
	return b
}

// HeaderFor builds the headers that depend on the host a request goes to, given that host's address
// (origin, no trailing slash). A caller whose request carries a proof of its own uses it, because a proof
// names the origin it is for: the retry on the second host must carry a proof for the second host.
type HeaderFor func(origin string) (http.Header, error)

// Send sends req to the preferred host and, on a 404 only, once to the other. Transport errors are not
// retried. A host is remembered as the one that works when it gives an answer that is not a 404 and not a
// server failure.
func (r *Router) Send(req api.Request) (*api.Result, error) {
	return r.SendFor(req, nil)
}

// SendFor is Send for a request with headers that name the host (see HeaderFor). headerFor runs once per
// host the request is sent to, and its headers are added to req.Header for that attempt only.
func (r *Router) SendFor(req api.Request, headerFor HeaderFor) (*api.Result, error) {
	return r.SendForContext(context.Background(), req, headerFor)
}

// SendForContext is SendFor with the caller's cancellation and deadline.
func (r *Router) SendForContext(ctx context.Context, req api.Request, headerFor HeaderFor) (*api.Result, error) {
	attempt := func(c *api.Client, origin string) (*api.Result, error) {
		if headerFor == nil {
			return c.SendContext(ctx, req)
		}
		h, err := headerFor(origin)
		if err != nil {
			return nil, err
		}
		own := req
		own.Header = req.Header.Clone()
		if own.Header == nil {
			own.Header = http.Header{}
		}
		for k, vs := range h {
			own.Header[k] = append([]string(nil), vs...)
		}
		return c.SendContext(ctx, own)
	}
	if r.single() {
		return attempt(r.gw, r.gateway)
	}
	first, second, firstIsIssuer := r.gw, r.is, false
	firstURL, secondURL := r.gateway, r.issuer
	if r.issuerFirst() {
		first, second, firstIsIssuer = r.is, r.gw, true
		firstURL, secondURL = r.issuer, r.gateway
	}
	res, err := attempt(first, firstURL)
	if err != nil {
		return res, err
	}
	// Finding 1335: a 404 alone does not mean "not served here", and a
	// MUTATION (unlike a read) must never be sent to a second host just
	// to double-check a decision the first host already made. An ETag
	// read earlier in the same flow can make the identity service
	// "preferred", so a later DELETE reaches it first; when it answers
	// its own canonical 404 (a grant that truly does not exist, not the
	// deliberate not_on_this_host "ask the other host" signal), that is
	// final -- retrying the DELETE on the gateway both repeats a
	// mutating request on a second host and risks the gateway's
	// unrelated, generic "no such route" 404 (which does not match
	// not_on_this_host's exact shape either) silently replacing the
	// producer's real answer. A read keeps retrying any 404 as before:
	// it has no side effects wherever it lands, and the existing
	// tie-break below already discards a wrong answer correctly.
	retryWorthy := res.StatusCode == http.StatusNotFound &&
		(methodAlwaysRetriesOn404(req.Method) || !isCanonicalRefusal(res))
	if !retryWorthy {
		if res.StatusCode < 500 {
			preferred.Store(r.key(), firstIsIssuer)
		}
		return res, nil
	}
	res2, err2 := attempt(second, secondURL)
	if err2 != nil {
		// A stop by the caller is the answer. It says nothing about the second host.
		if stop := ctx.Err(); stop != nil {
			return nil, stop
		}
		return res, nil // the second host is unreachable: the first host's 404 is the answer we have
	}
	if res2.StatusCode == http.StatusNotFound {
		// Neither host serves it (a genuine "no such role"). Keep the answer of the host that knows the
		// route: a not_on_this_host answer only says "wrong host".
		if isNotOnThisHost(res2) {
			return res, nil
		}
		return res2, nil
	}
	if res2.StatusCode < 500 {
		preferred.Store(r.key(), !firstIsIssuer)
	}
	return res2, nil
}

// isNotOnThisHost reports roid's answer for a route it serves only behind the other host.
func isNotOnThisHost(res *api.Result) bool {
	var b struct {
		Error struct {
			Reason string `json:"reason"`
		} `json:"error"`
	}
	return json.Unmarshal(res.Body, &b) == nil && b.Error.Reason == "not_on_this_host"
}

// methodAlwaysRetriesOn404 reports whether method has no side effects
// wherever it lands, so probing both hosts on any 404 (as this Router
// always has) stays safe: the tie-break below already discards whichever
// answer turns out wrong. A mutating method is not safe to repeat on a
// second host (finding 1335), so it retries only when the first host's
// 404 was not already a canonical refusal (see isCanonicalRefusal).
func methodAlwaysRetriesOn404(method string) bool {
	return method == http.MethodGet || method == http.MethodHead
}

// isCanonicalRefusal reports whether res is a host's own structured
// domain answer (any non-empty error.code), rather than a generic "no
// such route" 404 from a server that does not even recognise this
// endpoint. A host that answers with a real error code has executed the
// request and given its final, authoritative decision, which must never
// be replaced by retrying the other host (finding 1335) -- the one
// exception is not_on_this_host, the deliberate signal a route split
// across two hosts uses to mean "ask the other one", which is never a
// canonical refusal even though it is itself a structured error body.
func isCanonicalRefusal(res *api.Result) bool {
	if isNotOnThisHost(res) {
		return false
	}
	var b struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	return json.Unmarshal(res.Body, &b) == nil && b.Error.Code != ""
}
