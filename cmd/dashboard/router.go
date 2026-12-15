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

// Command dashboard is the TIDE read-only dashboard backend (Phase 4 D-D2).
// router.go declares the chi route tree as a single function so cmd/dashboard
// main.go AND router_test.go construct the same surface from a Dependencies
// struct. DASH-05 requires that EVERY registered handler be HTTP GET — the
// route table is walked by TestZeroMutationRoutes to enforce this at build
// time.
package main

import (
	"errors"
	"io/fs"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-logr/logr"
	"k8s.io/client-go/kubernetes"
	"sigs.k8s.io/controller-runtime/pkg/client"

	dashboardapi "github.com/jsquirrelz/tide/cmd/dashboard/api"
	"github.com/jsquirrelz/tide/cmd/dashboard/gitfetch"
	"github.com/jsquirrelz/tide/cmd/dashboard/hub"
	"github.com/jsquirrelz/tide/internal/budget"
)

// Dependencies is the injection surface for RegisterRoutes. cmd/dashboard
// main.go builds one with the controller-runtime client + the SSE hub +
// the embedded SPA filesystem; tests build one with a fake client + nil
// hub to assert route-table shape (zero-mutation guard).
type Dependencies struct {
	StageWorkspaceRoot string
	// BudgetDefaults mirrors the manager installation flags; nil means unknown.
	BudgetDefaults *budget.Defaults
	// Client is the controller-runtime client backed by the informer cache.
	// Per D-D2 the dashboard SA has read-only RBAC; this client is the
	// dashboard's source of truth for all reads.
	Client client.Client

	// JobsReader is the DIRECT (non-cached) reader the ProjectsHandler's
	// spend-index build Lists Jobs through (Phase 62 WR-01). main.go passes
	// mgr.GetAPIReader(); a cache-backed Jobs List would lazily start a Jobs
	// informer that can never sync under an RBAC regression, wedging the
	// cache-sync-gated probes on :8081. Nil (tests) falls back to Client.
	JobsReader client.Reader

	// Hub is the in-process Project-keyed SSE fan-out.
	// Plan 04-11's EventsHandler subscribes to this hub; tests pass nil to
	// skip the events-SSE route registration.
	Hub *hub.Hub

	// Clientset is the typed kubernetes.Interface used by the LogsHandler
	// (plan 04-11 Task 2) for the pods/log subresource — controller-runtime's
	// client.Client doesn't expose subresource streams, so the dashboard
	// needs a separate clientset alongside it. Tests pass nil to skip
	// the /tasks/{name}/log route registration.
	Clientset kubernetes.Interface

	// Log is the structured logger; the chi middleware chain uses it for
	// access logging and panics flow through Recoverer for 500s.
	Log logr.Logger

	// SPAFS is the embedded React SPA bundle (cmd/dashboard/embed.Dist
	// rebased at the `dist` sub-tree so HTTP file paths read directly).
	// Tests pass an empty/fs.FS stub to verify the route table without
	// requiring the real embed.
	SPAFS fs.FS

	// PrometheusEndpoint is the server-side Prometheus base URL the PromQL
	// proxy forwards to (Q1: proxy, not a second browser datasource). It
	// enters the process via the PROM_ENDPOINT env (set by main.go / the
	// phase-04 Helm chart). Empty is a VALID, non-error state: the proxy
	// handler self-degrades to an {status:unavailable} sentinel and the
	// routes are still registered, so the dashboard renders live-only CRD
	// views without Prometheus. Graceful degradation is first-class.
	PrometheusEndpoint string

	// Store is the gitfetch artifact cache (plan 37-03) backing the node
	// artifacts endpoint (DASH-01). The ArtifactsHandler is registered only
	// when Client, Clientset, AND Store are all non-nil; tests pass nil to
	// skip the /nodes/{kind}/{name}/artifacts route.
	Store *gitfetch.Store

	// TelemetryEnabled mirrors the chart's prometheus.enabled toggle (Phase
	// 38 TELEM-03 / D-14). main.go resolves it from the PROMETHEUS_ENABLED
	// env (falling back to PROM_ENDPOINT presence for legacy charts) and the
	// ConfigHandler exposes it to the UI so the Telemetry view's banner can
	// distinguish disabled-by-config from no-data.
	TelemetryEnabled bool

	// PhoenixBaseURL is the operator-set Phoenix base URL (Phase 46 OBS-04
	// / D-10). main.go resolves it from the PHOENIX_BASE_URL env (raw
	// passthrough, empty is the no-link sentinel) and the ConfigHandler
	// exposes it to the UI so the two dashboard deep-link mount points know
	// where to send the operator.
	PhoenixBaseURL string
}

// RegisterRoutes builds the dashboard's chi.Mux. DASH-05 invariant: EVERY
// route registered here MUST be HTTP GET — TestZeroMutationRoutes walks
// the resulting route tree at test time and fails the build on any
// non-GET method.
//
// Route table (Wave 5 + phase-02 PromQL proxy inventory + plan 26-04):
//
//	GET /healthz                              — process liveness
//	GET /readyz                               — process readiness
//	GET /api/v1/projects                      — list
//	GET /api/v1/projects/{name}               — single
//	GET /api/v1/projects/{name}/events        — SSE project events (plan 04-11)
//	GET /api/v1/projects/{name}/execution-dag — global execution DAG (plan 26-04, D-07)
//	GET /api/v1/projects/{name}/settings      — redacted project settings (plan 37-07, DASH-03)
//	GET /api/v1/plans/{name}                  — single plan + task cards (plan 04-17)
//	GET /api/v1/tasks/{name}                  — rich task detail (plan 04-17)
//	GET /api/v1/tasks/{name}/log              — SSE pod-log (plan 04-11)
//	GET /api/v1/nodes/{kind}/{name}/artifacts — node planning artifacts (plan 37-07, DASH-01)
//	GET /api/v1/query                         — PromQL instant query proxy (Q1, plan-02)
//	GET /api/v1/query_range                   — PromQL range query proxy (Q1, plan-02)
//	GET /api/v1/config                        — telemetry-enabled flag (Phase 38 TELEM-03)
//	GET /*                                    — SPA fallback (embed.FS)
//
// EventsHandler is registered only when deps.Hub is non-nil; LogsHandler
// only when deps.Clientset is non-nil. Tests pass nil for both to walk
// just the synchronous route shape.
// PromQL proxy routes (/query, /query_range) are ALWAYS registered —
// the handler self-degrades to {status:unavailable} when PrometheusEndpoint
// is empty (graceful degradation is first-class).
func RegisterRoutes(deps Dependencies) chi.Router {
	r := chi.NewRouter()

	r.Use(middleware.RequestID)
	r.Use(middleware.Recoverer)
	// Logger is added last so it sees the assigned RequestID; chi's stock
	// Logger writes to log.Default(); the structured logr.Logger
	// in deps.Log is reserved for handlers that need per-request fields.
	r.Use(middleware.Logger)

	// Process-level liveness/readiness — exposed on the API port too so
	// `curl :8080/healthz` works without the operator knowing about the
	// internal manager port. main.go ALSO registers manager-level healthz
	// on :8081 gated by informer cache sync; the path here is the
	// stop-gap that doesn't require apiserver connectivity to return 200.
	r.Get("/healthz", processHealthzHandler)
	r.Get("/readyz", processReadyzHandler)

	// API surface — DASH-05: GET-only. Plan 04-11 added the project-scoped
	// SSE events endpoint and the per-task pod-log SSE endpoint. Plan
	// 04-17 added /api/v1/plans/{name} + /api/v1/tasks/{name} (the
	// rich-detail GETs the SSE projection cannot carry).
	ph := &dashboardapi.ProjectsHandler{
		Client:     deps.Client,
		JobsReader: deps.JobsReader,
		Log:        deps.Log,
	}
	plansHandler := &dashboardapi.PlansHandler{
		Client: deps.Client,
		Log:    deps.Log,
	}
	dispatchesHandler := &dashboardapi.DispatchesHandler{
		Client: deps.Client, JobsReader: deps.JobsReader, BudgetDefaults: deps.BudgetDefaults,
		StageWorkspaceRoot: deps.StageWorkspaceRoot,
	}
	execDagHandler := &dashboardapi.ExecutionDAGHandler{
		Client: deps.Client,
		Log:    deps.Log,
	}
	tasksHandler := &dashboardapi.TasksHandler{
		Client:    deps.Client,
		Clientset: deps.Clientset, // MAY be nil — TasksHandler tolerates.
		Log:       deps.Log,
	}
	var eh *dashboardapi.EventsHandler
	if deps.Hub != nil {
		// WR-01 fix: pass the read-only client so the handler can do a
		// project-existence pre-check before promoting the response to
		// SSE framing.
		// 15-06: pass the same client as a cache-backed reader so the handler
		// emits an initial waves.snapshot frame on subscribe (UI-SPEC C3).
		eh = dashboardapi.NewEventsHandler(deps.Hub, deps.Log,
			dashboardapi.WithClient(deps.Client),
			dashboardapi.WithCacheReader(deps.Client))
	}
	var lh *dashboardapi.LogsHandler
	if deps.Clientset != nil {
		lh = dashboardapi.NewLogsHandler(deps.Client, deps.Clientset, deps.Log)
	}
	// SettingsHandler (plan 37-07, DASH-03) — read-only project settings; needs
	// only the CR client (secret refs are surfaced by NAME, never read).
	var sh *dashboardapi.SettingsHandler
	if deps.Client != nil {
		sh = &dashboardapi.SettingsHandler{
			Client: deps.Client,
			Log:    deps.Log,
		}
	}
	// ArtifactsHandler (plan 37-07, DASH-01) — needs the CR client, a typed
	// clientset (fetch-time git creds Secret read), AND the gitfetch Store.
	// Registered only when all three are present (mirrors the lh/eh pattern).
	var ah *dashboardapi.ArtifactsHandler
	if deps.Client != nil && deps.Clientset != nil && deps.Store != nil {
		ah = &dashboardapi.ArtifactsHandler{
			StageWorkspaceRoot: deps.StageWorkspaceRoot,
			JobsReader:         deps.JobsReader,
			Client:             deps.Client,
			Clientset:          deps.Clientset,
			Store:              deps.Store,
			Log:                deps.Log,
		}
	}
	// PromQL proxy handler (Q1: proxy, not a second browser datasource).
	// Registered unconditionally — the handler self-degrades to an
	// {status:unavailable} sentinel on an empty endpoint so the dashboard
	// renders live-only CRD views without Prometheus (graceful degradation).
	promHandler := &dashboardapi.PrometheusHandler{
		Endpoint: deps.PrometheusEndpoint,
		Log:      deps.Log,
	}
	// Config handler (Phase 38 TELEM-03 / D-14) — exposes the resolved
	// telemetry-enabled boolean so the UI banner can distinguish
	// disabled-by-config from no-data. Always registered; GET-only (DASH-05).
	configHandler := &dashboardapi.ConfigHandler{
		TelemetryEnabled: deps.TelemetryEnabled,
		PhoenixBaseURL:   deps.PhoenixBaseURL,
		Log:              deps.Log,
	}
	r.Route("/api/v1", func(r chi.Router) {
		r.Get("/projects", ph.List)
		r.Get("/projects/{name}", ph.Get)
		r.Get("/projects/{name}/dispatches", dispatchesHandler.Get)
		r.Get("/projects/{name}/scopes", dispatchesHandler.GetScopes)
		r.Get("/projects/{name}/activity", dispatchesHandler.GetActivity)
		r.Get("/projects/{name}/budget", dispatchesHandler.GetBudget)
		r.Get("/projects/{name}/workflow", dispatchesHandler.GetWorkflow)
		r.Get("/projects/{name}/inspector", dispatchesHandler.GetInspector)
		r.Get("/projects/{name}/execution-dag", execDagHandler.Get)
		r.Get("/plans/{name}", plansHandler.Get)
		r.Get("/tasks/{name}", tasksHandler.Get)
		if sh != nil {
			r.Get("/projects/{name}/settings", sh.Get)
		}
		if ah != nil {
			r.Get("/nodes/{kind}/{name}/artifacts", ah.Get)
		}
		if eh != nil {
			r.Get("/projects/{name}/events", eh.ServeHTTP)
		}
		if lh != nil {
			r.Get("/tasks/{name}/log", lh.ServeHTTP)
			dispatchLogs := &dashboardapi.DispatchLogsHandler{Inventory: dispatchesHandler, Logs: lh}
			r.Get("/projects/{name}/dispatch-log", dispatchLogs.ServeHTTP)
		}
		// PromQL proxy routes — always registered per DASH-05 (GET-only).
		// Handler self-degrades to {status:unavailable} when endpoint is empty.
		r.Get("/query", promHandler.Query)
		r.Get("/query_range", promHandler.QueryRange)
		// Composed path: "/api/v1/config" (Phase 38 TELEM-03).
		r.Get("/config", configHandler.Get)
	})

	// SPA fallback (D-X2 single-image deploy). Serves the embedded
	// `dist/` tree; on any path that doesn't resolve to a file, serves
	// `index.html` so React Router's client-side routes work on direct
	// navigation. nil SPAFS = 404 (tests inject nil to assert the route
	// is registered without exercising the file system).
	//
	// Registered via r.Get (NOT r.Handle) — DASH-05 / T-04-D5: r.Handle
	// registers for ALL methods including POST/PATCH/PUT/DELETE which
	// would mass-violate the zero-mutation guard. r.Get binds GET only;
	// any other method on the wildcard path falls through to chi's
	// default 405 MethodNotAllowed.
	if deps.SPAFS != nil {
		spaHandler := spaFallback(deps.SPAFS)
		r.Get("/*", spaHandler.ServeHTTP)
	} else {
		// Stub: register a Get handler so the route table walker still
		// sees a single `/*` GET entry (DASH-05 zero-mutation invariant
		// covers this code path too).
		r.Get("/*", func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "SPA assets not embedded", http.StatusNotFound)
		})
	}

	return r
}

// processHealthzHandler is the API-port liveness probe. It does NOT gate on
// informer-cache sync — that's the manager-port `/healthz` (registered in
// main.go via mgr.AddHealthzCheck). This handler returns 200 the instant
// the HTTP server is bound, which is what `kubectl exec curl localhost:8080`
// from inside the dashboard Pod expects.
func processHealthzHandler(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ok"))
}

// processReadyzHandler mirrors processHealthzHandler. The cache-sync-gated
// readiness check is on the manager port (:8081) so Helm's readinessProbe
// can target it; the API-port `/readyz` exists so the SPA can probe
// "is my backend up?" without needing manager-port access.
func processReadyzHandler(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ok"))
}

// spaFallback serves static files from the embedded SPA bundle and falls
// back to `index.html` for any path that doesn't resolve to a real file
// (React Router client-side routing).
//
// Uses http.ServeFileFS (Go 1.22+) rather than http.FileServer because
// FileServer issues 301 redirects between `/index.html` ↔ `/`, which
// combined with a fallback-to-index strategy produces a redirect loop
// for any not-found path. ServeFileFS reads a specific named file with
// no redirect logic — exactly the SPA-fallback semantics we want.
//
// Security: fs.Stat + ServeFileFS read against the embed.FS root; `..`
// traversal is rejected by the fs.FS contract.
func spaFallback(spa fs.FS) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Normalize the URL path. chi's `/*` parameter has the leading
		// slash stripped; we want to read against the embed root.
		urlPath := strings.TrimPrefix(r.URL.Path, "/")
		if urlPath == "" {
			urlPath = "index.html"
		}
		// Attempt to stat the requested file; on miss OR on a directory
		// (the embed.FS may contain `assets/` etc.), serve index.html
		// — React Router does the rest client-side.
		info, err := fs.Stat(spa, urlPath)
		if err != nil {
			if !errors.Is(err, fs.ErrNotExist) {
				http.Error(w, "failed to stat asset", http.StatusInternalServerError)
				return
			}
			http.ServeFileFS(w, r, spa, "index.html")
			return
		}
		if info.IsDir() {
			http.ServeFileFS(w, r, spa, "index.html")
			return
		}
		http.ServeFileFS(w, r, spa, urlPath)
	})
}
