/*
Copyright 2026 TIDE Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package credproxy

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
)

// RouteSpec is a (method, path-prefix) tuple for the per-Project credproxy
// allowlist extension (Phase 04.1 P4.2). This type is intentionally duplicated
// from api/v1alpha3.RouteSpec — the credproxy package MUST NOT import
// api/v1alpha3 (providerfirewall analyzer rule); JSON serialisation at the
// TIDE_ALLOWED_ROUTES env-var boundary bridges the two types.
type RouteSpec struct {
	Method     string `json:"method"`
	PathPrefix string `json:"pathPrefix"`

	// Provider names the provider route (by table Prefix, without the
	// leading slash — e.g. "anthropic", "openai") this extra route belongs
	// to (Phase 63 D-09). Empty defaults to "anthropic": every
	// TIDE_ALLOWED_ROUTES entry authored before Phase 63 carries no
	// Provider field and must keep applying to the Anthropic route
	// unchanged.
	Provider string `json:"provider,omitempty"`
}

// effectiveProvider returns r.Provider, defaulting to "anthropic" when unset
// (legacy extra-route entries — see the Provider field doc).
func (r RouteSpec) effectiveProvider() string {
	if r.Provider == "" {
		return "anthropic"
	}
	return r.Provider
}

// Proxy is the HTTPS reverse-proxy sidecar that validates HMAC-signed bearer
// tokens and injects the real ANTHROPIC_API_KEY on outbound requests.
//
// It runs as a Kubernetes native sidecar (D-C1) listening on 127.0.0.1:8443.
// The subagent container submits requests to this proxy using a short-lived
// signed token; the proxy verifies the token and replaces it with the real
// API key before forwarding to the upstream (api.anthropic.com or override).
//
// Token validation delegates to Verify (token.go); invalid tokens return
// HTTP 401 with a structured body (T-02-05-01 / T-02-05-06).
//
// Phase 13 D-04: billingHalted is an atomic flag set by ModifyResponse on the
// first credit-exhaustion 400. Once set, every subsequent valid signed request
// is short-circuited locally (HTTP 400 + X-Tide-Billing-Halt: true) without
// contacting the upstream. This prevents context ramps after a billing dry-out.
type Proxy struct {
	PlannerRequestBytes int
	Endpoint            *pkgdispatch.InferenceEndpoint

	SigningKey      []byte // from Secret tide-signing-key (envFrom)
	ExpectedTaskUID string // from env TIDE_TASK_UID

	// ProviderKeys maps a provider route's Prefix (e.g. "/anthropic",
	// "/openai") to that route's real API key (Phase 63 D-09). Replaces the
	// old single-upstream/single-key fields — the SAME lookup that resolves
	// a route's upstream (providerRoute.Upstream) also resolves its key
	// here, so the two can never diverge (T-63-04-02 mitigate). A provider
	// route absent from this map has no key configured; Handler builds no
	// reverse proxy for it, so a request is refused rather than forwarded
	// keyless (T-63-04-06 mitigate).
	ProviderKeys map[string]string

	// UpstreamOverrides optionally overrides a provider route's compiled
	// Upstream base URL, keyed by the same Prefix. Absent entries fall
	// back to the route table's compiled default. Exists so tests and
	// operator-configured stub endpoints can redirect a route without
	// touching the compiled table. Invalid or empty entries fail startup.
	UpstreamOverrides map[string]string

	ListenAddr        string // "127.0.0.1:8443"
	CertFile, KeyFile string // /etc/tide/proxy/{cert.pem,key.pem}

	// ExtraAllowedRoutes carries operator-extended (method, path-prefix) tuples
	// populated from TIDE_ALLOWED_ROUTES env var (Phase 04.1 P4.2). The
	// hardcoded per-route allowlist baseline is ALWAYS checked first and
	// cannot be removed — operator additions are additive, never
	// restrictive, and (Phase 63 D-09) never widen across providers: an
	// extra route only applies to the provider route named by its
	// effectiveProvider().
	ExtraAllowedRoutes []RouteSpec

	// TeeBodyDir, when non-empty, enables the FAIL-path body capture for the
	// CACHE-01 spike (Phase 20 D-02). Each forwarded /v1/messages request body
	// is written to a sequentially-numbered file (req-1.json, req-2.json, …)
	// inside TeeBodyDir so the two-pod request bodies can be diffed for prefix
	// divergence. Default empty = disabled (no behavior change to normal runs).
	//
	// Security invariants enforced by the tee:
	//   - Only the outbound request BODY is written; the real ANTHROPIC_API_KEY
	//     is a header injected by the Director and does not appear in the body.
	//   - ANTHROPIC_API_KEY and x-api-key headers are never captured.
	//   - Each tee file is capped at teeBodMaxSize bytes.
	//   - The caller (the spike) must create TeeBodyDir with 0700 permissions
	//     and clean it up after the spike exits.
	TeeBodyDir string

	// billingHalted is set to 1 by ModifyResponse on the first detected
	// credit-exhaustion 400 (D-04). Subsequent requests short-circuit before
	// reaching the upstream. Uses atomic.Bool for safe concurrent access.
	billingHalted atomic.Bool

	// teeMu guards teeSeq for atomic-increment-safe sequential numbering.
	teeMu  sync.Mutex
	teeSeq int
}

// isCreditExhaustion returns true if the upstream HTTP response body contains
// Anthropic's credit-exhaustion error signal.
//
// Classification: case-insensitive substring "credit balance" — conservative
// to survive Anthropic API message rewording (T-13-06 mitigate). Never
// exact-match the error string; Anthropic has reworded it before.
//
// Provider-firewall: this is the Anthropic-specific classification at the HTTP
// boundary. It lives in internal/credproxy (the legal home per the firewall
// analyzer rule). Do NOT import api/v1alpha3 or controller-runtime here.
func isCreditExhaustion(body []byte) bool {
	return strings.Contains(strings.ToLower(string(body)), "credit balance")
}

// isAllowedForRoute returns true iff (method, path) is permitted for route
// (Phase 63 D-09) — the per-provider dispatch mechanism Handler uses. path is
// expected to already be prefix-stripped.
//
// Checked in two steps: route's OWN allowlist first (the baseline, carried
// over verbatim per provider — see providers.go), then any Project-supplied
// ExtraAllowedRoutes bound to THIS route's provider. An extra route bound to
// a different provider (or the legacy no-Provider default of "anthropic")
// never widens a different route's allowlist (T-63-04-05 mitigate).
func (p *Proxy) isAllowedForRoute(route providerRoute, method, path string) bool {
	if route.isAllowed(method, path) {
		return true
	}
	providerName := strings.TrimPrefix(route.Prefix, "/")
	for _, r := range p.ExtraAllowedRoutes {
		if r.effectiveProvider() != providerName {
			continue
		}
		if method == r.Method && (path == r.PathPrefix || strings.HasPrefix(path, r.PathPrefix+"/")) {
			return true
		}
	}
	return false
}

// teeBodyMaxSize caps the number of request body bytes written to each tee
// file. Requests larger than this limit are truncated at the cap — the prefix
// is sufficient for diffing the per-pod system prompt divergence.
const teeBodyMaxSize = 1 << 20 // 1 MiB

// requestSlotGrace is how long a request waits for a free slot before it is refused.
// A worker has its answer a moment before the proxy frees that answer's slot.
const requestSlotGrace = time.Second

// requestSlots holds as many requests as the Job may have open at its endpoint.
func (p *Proxy) requestSlots() chan struct{} {
	if p.Endpoint == nil {
		return nil
	}
	return make(chan struct{}, p.Endpoint.RequestsPerJob())
}

// takeRequestSlot reports whether the request got a slot. If not, it is answered.
func takeRequestSlot(w http.ResponseWriter, r *http.Request, slots chan struct{}) bool {
	grace := time.NewTimer(requestSlotGrace)
	defer grace.Stop()
	select {
	case slots <- struct{}{}:
		return true
	case <-r.Context().Done():
	case <-grace.C:
		http.Error(w, fmt.Sprintf("inference endpoint already has %d requests of this Job in flight", cap(slots)), http.StatusTooManyRequests)
	}
	return false
}

// teeBody writes a copy of body to a sequentially-numbered file under
// p.TeeBodyDir (e.g. req-1.json, req-2.json). Called only when TeeBodyDir is
// non-empty. Write errors are logged but do not abort the request — the tee is
// diagnostic; the upstream path must not be disrupted by a tee failure.
//
// Security: body is the raw request body forwarded to the upstream; it does NOT
// contain the real ANTHROPIC_API_KEY (that is a header injected by the Director
// after the body is read). Signing tokens in the Authorization / x-api-key
// request headers are likewise not captured here.
func (p *Proxy) teeBody(body []byte) {
	if len(body) > teeBodyMaxSize {
		body = body[:teeBodyMaxSize]
	}
	p.teeMu.Lock()
	p.teeSeq++
	seq := p.teeSeq
	p.teeMu.Unlock()

	name := filepath.Join(p.TeeBodyDir, fmt.Sprintf("req-%d.json", seq))
	if err := os.WriteFile(name, body, 0600); err != nil {
		log.Printf("credproxy: tee-body-dir: failed to write %s: %v", name, err)
	}
}

// Handler returns an http.Handler that validates incoming bearer tokens and
// dispatches approved requests through the provider route table (Phase 63
// D-09), forwarding to the resolved route's upstream with that route's own
// real API key injected.
//
// Token extraction order (per D-C1 subagent SDK header behaviour):
//  1. Authorization header (strip "Bearer " prefix)
//  2. x-api-key header (Anthropic SDK alternate form)
//
// Verify runs FIRST, before any route resolution — an unauthenticated
// request never reaches route resolution (T-63-04-01 mitigate). On Verify
// failure: 401 with body "unauthorized: <reason>". On success: the request's
// path is resolved via lookupRoute; Authorization + x-api-key are rewritten
// to that route's own key; Host is set to that route's upstream Host; all
// other headers (including anthropic-version) pass through unchanged.
func (p *Proxy) Handler() (http.Handler, error) {
	inferenceFlight := p.requestSlots()

	if err := validateUpstreamOverrides(p.UpstreamOverrides); err != nil {
		return nil, err
	}
	// One reverse proxy per KEYED provider route, built once at construction
	// time. A route with no configured key (absent from p.ProviderKeys) gets
	// no entry here — Handler refuses a request to that route rather than
	// forwarding it keyless (T-63-04-06 mitigate).
	proxies := make(map[string]*httputil.ReverseProxy, len(providerRoutes))

	for _, route := range providerRoutes {
		if p.Endpoint != nil && route.Prefix != "/"+p.Endpoint.Vendor() {
			continue
		}
		realKey, hasKey := p.ProviderKeys[route.Prefix]
		if !hasKey || realKey == "" {
			continue
		}

		upstream, err := p.endpointUpstream(route)
		if err != nil {
			return nil, err
		}

		rp := httputil.NewSingleHostReverseProxy(upstream)
		host := upstream.Host
		routeKey := realKey
		classifier := route.IsBillingExhaustion
		routePrefix := route.Prefix
		// ModifyResponse never fails, so this sees only a failed upstream round
		// trip. The worker may retry inference only after a typed transport
		// failure (stage-schema inference_transport), which a synthesized 502
		// would hide. A typed network error or truncated exchange aborts the
		// downstream connection so the interruption reaches the worker as one.
		// Anything else, such as a refused egress CONNECT, is a deterministic
		// refusal and stays a 502 that never earns a retry.
		rp.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
			// stdlib log — credproxy must NOT import controller-runtime (providerfirewall boundary).
			log.Printf("upstream round trip failed: %s %s: %v", routePrefix, r.URL.Path, err)
			var network net.Error
			if errors.As(err, &network) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				panic(http.ErrAbortHandler)
			}
			w.WriteHeader(http.StatusBadGateway)
		}

		//nolint:staticcheck // SA1019: rp.Director is load-bearing credproxy security semantics (header rewrite firewall);
		// migrating to Rewrite is out of scope for lint hygiene and would alter the security-critical request path.
		origDirector := rp.Director
		rp.Director = func(req *http.Request) { //nolint:staticcheck // SA1019: see above — credproxy Director firewall
			origDirector(req)
			req.Host = host
			// Replace signed-token with real key in both header forms that
			// Anthropic/OpenAI SDKs may send (D-C1 bearer-token contract).
			req.Header.Set("Authorization", "Bearer "+routeKey)
			req.Header.Set("x-api-key", routeKey)
			// The provider-version header and other headers pass through
			// untouched.
		}

		// Phase 13 D-04, generalized by Phase 63 D-09/D-11/D-12: ModifyResponse
		// inspects error responses (>=400) using THIS route's own billing
		// classifier. On detection, it sets the billingHalted latch shared by
		// every route in THIS credproxy process (one sidecar per Task pod —
		// the latch's short-circuit is per-pod, never cross-pod), so this
		// pod's subsequent requests to ANY route short-circuit without
		// contacting their upstream, regardless of which provider tripped it
		// (D-11's cross-route half). The genuinely PROJECT-wide behavior is a
		// separate mechanism: the CONTROLLER sets the BillingHalt Project
		// condition after reading the halt evidence from the dispatch
		// (billing_halt.go) — no latch state propagates between pods. The
		// body is passed through byte-identical to the subagent (RESEARCH
		// Pitfall 5: always restore resp.Body after io.ReadAll, even on error
		// paths). Success responses (< 400) are never read, so streaming
		// completions are untouched.
		rp.ModifyResponse = func(resp *http.Response) error {
			// The SDK follows redirects by default. A named endpoint cannot move
			// inference to a different destination through an upstream Location.
			if p.Endpoint != nil && resp.StatusCode >= 300 && resp.StatusCode < 400 {
				_ = resp.Body.Close()
				resp.StatusCode = http.StatusBadGateway
				resp.Header.Del("Location")
				resp.Body = io.NopCloser(strings.NewReader("inference endpoint redirect refused"))
				resp.ContentLength = int64(len("inference endpoint redirect refused"))
				resp.Header.Set("Content-Length", strconv.FormatInt(resp.ContentLength, 10))
				return nil
			}

			if resp.StatusCode < 400 {
				return nil
			}
			body, err := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			// Always restore the body before returning, even on read error.
			if err != nil {
				resp.Body = io.NopCloser(bytes.NewReader(nil))
				return nil
			}
			resp.Body = io.NopCloser(bytes.NewReader(body))
			if classifier(resp.StatusCode, body) {
				// The worker classifies its failed model call by this header,
				// so the first exhaustion needs it as much as the latched ones.
				resp.Header.Set(pkgdispatch.BillingHaltHeader, "true")
				p.billingHalted.Store(true)
				// stdlib log — credproxy must NOT import controller-runtime (providerfirewall boundary).
				log.Printf("billing-halt: %s billing/quota exhaustion detected at credproxy (status=%d)", routePrefix, resp.StatusCode)
			}
			return nil
		}

		proxies[route.Prefix] = rp
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Extract bearer token: try Authorization Bearer first, then x-api-key.
		token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if token == "" {
			token = r.Header.Get("x-api-key")
		}

		if err := Verify(p.SigningKey, token, p.ExpectedTaskUID); err != nil {
			http.Error(w, "unauthorized: "+err.Error(), http.StatusUnauthorized)
			return
		}

		// Phase 63 D-09: ONE lookup resolves the route, and it is the same
		// lookup that already picked the route's upstream/key/classifier at
		// construction time above (T-63-04-02 mitigate). An unroutable path,
		// a route with no configured key, or a path outside that route's own
		// allowlist (baseline + provider-scoped ExtraAllowedRoutes) is
		// refused before any upstream contact — reusing the existing
		// unlisted-route refusal shape (CR-04).
		route, strippedPath, ok := lookupRoute(r.URL.Path)
		if p.Endpoint != nil {
			if !takeRequestSlot(w, r, inferenceFlight) {
				return
			}
			defer func() { <-inferenceFlight }()
		}
		if !p.enforceEndpointRequest(w, r, strippedPath) {
			return
		}
		rp, hasProxy := proxies[route.Prefix]
		if !ok || !hasProxy || !p.isAllowedForRoute(route, r.Method, strippedPath) {
			http.Error(w, "forbidden: route not allowed", http.StatusForbidden)
			return
		}

		// CACHE-01 FAIL-path body tee (Phase 20 D-02). When TeeBodyDir is set,
		// snapshot the outbound request body before forwarding so the two-pod
		// prefix divergence can be diffed. The body is read, teed, then restored
		// on r.Body so the reverse-proxy Director can forward it unmodified.
		// This branch only runs for the bare /v1/messages endpoint (the spike
		// target route) — checked against strippedPath so it fires
		// identically whether the request arrived prefixed or unprefixed.
		if p.TeeBodyDir != "" && strippedPath == anthropicMessagesPath && r.Body != nil {
			raw, readErr := io.ReadAll(io.LimitReader(r.Body, teeBodyMaxSize+1))
			_ = r.Body.Close()
			if readErr == nil {
				p.teeBody(raw)
			} else {
				log.Printf("credproxy: tee-body-dir: failed to read request body: %v", readErr)
			}
			// Restore body so the reverse-proxy can forward it normally.
			r.Body = io.NopCloser(bytes.NewReader(raw))
			r.ContentLength = int64(len(raw))
		}

		// Phase 13 D-04, D-11: fail-fast latch. After the first
		// billing/quota-exhaustion response from EITHER provider, short-circuit
		// every subsequent request from THIS pod — to ANY route — locally
		// without contacting the upstream. The latch is per-credproxy-process
		// (one sidecar per Task pod): D-11's contract here is cross-ROUTE,
		// not cross-pod — the project-wide hold is the controller's
		// BillingHalt Project condition (billing_halt.go), never this latch
		// propagating between pods.
		//
		// The worker classifies by the BillingHaltHeader on this response and
		// on the real classified one, never by body text, so the synthetic body
		// carries no provider wording. A latched response is real evidence: an
		// earlier response in this same pod was classified. The controller
		// ignores evidence from a dispatch that started before the operator's
		// last billing resume.
		if p.billingHalted.Load() {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set(pkgdispatch.BillingHaltHeader, "true")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = fmt.Fprint(w, `{"type":"error","error":{"type":"invalid_request_error",`+
				`"message":"TIDE billing halt is active (cached at credproxy); upstream not contacted. `+
				`Run tide resume after refilling credits."}}`)
			return
		}

		r.URL.Path = strippedPath
		rp.ServeHTTP(w, r)
	}), nil
}

// ListenAndServe starts the TLS server and blocks until ctx is cancelled, at
// which point it calls srv.Shutdown(ctx) for a graceful drain.
//
// CertFile and KeyFile must point at the cert + key written by MintSelfSignedCert.
func (p *Proxy) ListenAndServe(ctx context.Context) error {
	handler, err := p.Handler()
	if err != nil {
		return err
	}
	srv := &http.Server{
		Addr:      p.ListenAddr,
		Handler:   handler,
		TLSConfig: &tls.Config{MinVersion: tls.VersionTLS12},
	}

	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.ListenAndServeTLS(p.CertFile, p.KeyFile)
	}()

	select {
	case <-ctx.Done():
		return srv.Shutdown(context.Background())
	case err := <-errCh:
		return err
	}
}
