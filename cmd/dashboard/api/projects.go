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

// Package api implements the dashboard backend's REST handlers (Phase 4
// D-D2 — read-only). All handlers are HTTP GET; DASH-05's
// TestZeroMutationRoutes (cmd/dashboard/router_test.go) walks the chi
// route tree and fails the build on any non-GET registration.
package api

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-logr/logr"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/owner"
	"github.com/jsquirrelz/tide/pkg/otelai"
)

// ProjectsHandler serves GET /api/v1/projects + GET /api/v1/projects/{name}.
// Per D-D2 the Client is the dashboard's read-only controller-runtime
// client (informer-cache-backed); no Create/Update/Patch/Delete calls
// anywhere in this package — the threat model (T-04-D2) is mitigated by
// not having the verbs in the code path.
type ProjectsHandler struct {
	Client client.Client
	Log    logr.Logger
}

// projectCondition is the JSON shape of a single entry in the
// blockingConditions array. Mirrors taskCondition in tasks.go (same package)
// with the addition of Message — the controller-stamped string surfaced
// verbatim as the badge's native tooltip (UI-SPEC C1). The whitelist (see
// summarize) limits entries to three types; at most 3
// entries per project keep the response size bounded per the "stripped down"
// doctrine in the projectSummary comment below.
type projectCondition struct {
	Type    string `json:"type"`
	Reason  string `json:"reason"`
	Message string `json:"message"`
	Age     string `json:"age"`
}

// projectSummary is the JSON shape returned by the List handler — one
// entry per Project. Stripped down from the full CRD to bound response
// size and avoid surfacing transient fields (managedFields, etc.) the
// dashboard never needs.
//
// TopologyMode is listed for every Project so the workbench can label a
// legacy-topology Project as unsupported instead of hiding it.
//
// The run state and last activity are absent when they could not be read. Phase
// is empty for a Stage Project except while a budget cap holds it.
type projectSummary struct {
	scopeRun
	LastActivityAt     *metav1.Time                     `json:"lastActivityAt,omitempty"`
	TopologyMode       tidev1alpha3.ProjectTopologyMode `json:"topologyMode"`
	UID                string                           `json:"uid"`
	Name               string                           `json:"name"`
	Namespace          string                           `json:"namespace"`
	Phase              string                           `json:"phase"`
	Budget             budgetSummary                    `json:"budget"`
	BlockingConditions []projectCondition               `json:"blockingConditions"`
}

// budgetSummary captures the three Budget fields the dashboard's status
// pills render (D-UI-SPEC budget chip). The full BudgetConfig +
// BudgetStatus pair is exposed but bounded; `withinBudget` is the
// derived predicate the UI uses.
type budgetSummary struct {
	CapCents     int64 `json:"capCents"`
	CurrentSpend int64 `json:"currentSpend"`
	WithinBudget bool  `json:"withinBudget"`
}

// projectDetail extends projectSummary with the run's deep-link trace
// identity. Stage membership is served separately by the scopes endpoint.
//
// TraceID/TraceSpanID (Phase 46 OBS-04 / D-11): TraceID is deterministically
// derived from the Project's UID via otelai.TraceIDFromUID (same UID always
// yields the same hex); TraceSpanID mirrors Status.ProjectTraceSpanID
// directly. Both omitempty — a derive error or a not-yet-synthesized span
// leaves the field absent, never fabricated (T-46-02).
type projectDetail struct {
	projectSummary
	TraceID     string `json:"traceId,omitempty"`
	TraceSpanID string `json:"traceSpanId,omitempty"`
}

// errorBody is the JSON shape returned on every non-2xx response.
type errorBody struct {
	Error string `json:"error"`
}

// List implements GET /api/v1/projects[?namespace=foo]. Returns a JSON
// array of projectSummary; empty array (NOT 404) when no projects exist.
// Stopped runs come first, then running, waiting and accepted ones, each group
// by latest activity. The order is stable: informer-cache reads are not.
// Optional `namespace` query param filters; absent = all namespaces.
func (h *ProjectsHandler) List(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	namespace := r.URL.Query().Get("namespace")

	var opts []client.ListOption
	if namespace != "" {
		opts = append(opts, client.InNamespace(namespace))
	}

	var projects tidev1alpha3.ProjectList
	if err := h.Client.List(ctx, &projects, opts...); err != nil {
		h.Log.Error(err, "list projects failed")
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("failed to list projects: %s", err.Error()))
		return
	}

	// Pre-allocate so an empty result still serializes as `[]`, not
	// `null` — D-UI-SPEC empty-state contract relies on the empty-array
	// distinction client-side.
	summaries := make([]projectSummary, 0, len(projects.Items))
	stages, tasks, err := h.stageScopes(ctx, opts)
	if err != nil {
		h.Log.Error(err, "list Stage scopes failed; run states are omitted")
	}
	for i := range projects.Items {
		p := &projects.Items[i]
		summary := summarize(p)
		if err == nil && p.Spec.TopologyMode.Effective() == tidev1alpha3.TopologyModeStages {
			members, objects := projectMembers(p, stages[p.UID], tasks[p.UID])
			summary.scopeRun, summary.LastActivityAt = runStates(p, members, objects)[string(p.UID)], lastActivity(p, objects)
		}
		summaries = append(summaries, summary)
	}
	slices.SortFunc(summaries, compareRuns)

	writeJSON(w, http.StatusOK, summaries)
}

// stageScopes reads every Stage and Task once, grouped by the Project UID each
// one declares. projectMembers still decides membership.
func (h *ProjectsHandler) stageScopes(ctx context.Context, opts []client.ListOption) (map[types.UID][]tidev1alpha3.Stage, map[types.UID][]tidev1alpha3.Task, error) {
	var stageList tidev1alpha3.StageList
	var taskList tidev1alpha3.TaskList
	if err := h.Client.List(ctx, &stageList, opts...); err != nil {
		return nil, nil, err
	}
	if err := h.Client.List(ctx, &taskList, opts...); err != nil {
		return nil, nil, err
	}
	stages, tasks := make(map[types.UID][]tidev1alpha3.Stage), make(map[types.UID][]tidev1alpha3.Task)
	for _, scope := range stageList.Items {
		uid := types.UID(scope.Spec.ProjectRef.UID)
		stages[uid] = append(stages[uid], scope)
	}
	for _, task := range taskList.Items {
		if task.Spec.ProjectRef != nil {
			uid := types.UID(task.Spec.ProjectRef.UID)
			tasks[uid] = append(tasks[uid], task)
		}
	}
	return stages, tasks, nil
}

func compareRuns(a, b projectSummary) int {
	urgency := func(p projectSummary) int {
		if rank, ok := runUrgency[p.RunState]; ok {
			return rank
		}
		return len(runUrgency)
	}
	active := func(p projectSummary) time.Time {
		if p.LastActivityAt == nil {
			return time.Time{}
		}
		return p.LastActivityAt.Time
	}
	return cmp.Or(cmp.Compare(urgency(a), urgency(b)), active(b).Compare(active(a)), cmp.Compare(a.Namespace, b.Namespace), cmp.Compare(a.Name, b.Name))
}

// Get implements GET /api/v1/projects/{name}[?namespace=foo]. Returns a
// projectDetail for a Stage Project. 404 with JSON body when the project
// doesn't exist; 422 for a legacy-topology Project; 500 with JSON body on
// apiserver errors.
//
// SC-7 fix: when ?namespace= is absent, performs a cross-namespace List and
// returns the first project whose Name matches. This mirrors the all-namespace
// behavior of List — so the dashboard's "click through from list to detail"
// path works for projects in any namespace (e.g. tide-sample-medium).
func (h *ProjectsHandler) Get(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	name := chi.URLParam(r, "name")
	namespace := r.URL.Query().Get("namespace")

	if namespace != "" {
		// Fast path: namespace explicitly provided — direct lookup.
		var p tidev1alpha3.Project
		if err := h.Client.Get(ctx, client.ObjectKey{Namespace: namespace, Name: name}, &p); err != nil {
			if apierrors.IsNotFound(err) {
				writeError(w, http.StatusNotFound, fmt.Sprintf("project %s not found", name))
				return
			}
			h.Log.Error(err, "get project failed", "name", name, "namespace", namespace)
			writeError(w, http.StatusInternalServerError, fmt.Sprintf("failed to get project: %s", err.Error()))
			return
		}
		h.writeDetail(w, &p)
		return
	}

	// Cross-namespace fallback: list all projects and find the first by name.
	// This is the SC-7 fix — the dashboard's List endpoint searches all
	// namespaces; Get must behave consistently when ?namespace= is absent.
	var projects tidev1alpha3.ProjectList
	if err := h.Client.List(ctx, &projects); err != nil {
		h.Log.Error(err, "list projects for cross-namespace Get failed", "name", name)
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("failed to get project: %s", err.Error()))
		return
	}
	for i := range projects.Items {
		if projects.Items[i].Name == name {
			h.writeDetail(w, &projects.Items[i])
			return
		}
	}
	writeError(w, http.StatusNotFound, fmt.Sprintf("project %s not found", name))
}

// writeDetail answers with the projectDetail for a Stage Project and fails
// closed for a legacy-topology Project.
func (h *ProjectsHandler) writeDetail(w http.ResponseWriter, p *tidev1alpha3.Project) {
	if rejectLegacyTopology(w, p) {
		return
	}
	detail := projectDetail{
		projectSummary: summarize(p),
		TraceSpanID:    p.Status.ProjectTraceSpanID,
	}
	// TraceID (D-11): deterministic derivation from the Project's own UID.
	// On error (e.g. a malformed test-fixture UID), leave TraceID empty —
	// never fail the request (T-46-02: observability never gates).
	if traceID, err := otelai.TraceIDFromUID(string(p.UID)); err == nil {
		detail.TraceID = traceID.String()
	}
	writeJSON(w, http.StatusOK, detail)
}

// summarize collapses a Project CRD into the projectSummary JSON shape.
// withinBudget is the derived predicate the UI's budget pill renders:
// false iff a positive AbsoluteCapCents is configured AND CostSpentCents
// has met or exceeded it. Zero cap = no enforcement = always within.
//
// BlockingConditions is populated by iterating p.Status.Conditions and
// keeping only entries where Type is ConditionBudgetBlocked,
// ConditionBillingHalt, or ConditionVerifyHalt (Phase 53 D-09) AND
// Status == ConditionTrue. Pre-allocated to bound payload size so zero
// matches serialize as [] not null (D-UI-SPEC empty-array contract). Age
// uses the same formatAge helper from tasks.go (same package). Whitelist
// limits exposure to exactly these 3 types per T-14-06-01/02/03 + T-53-09.
func summarize(p *tidev1alpha3.Project) projectSummary {
	cap := p.Spec.Budget.AbsoluteCapCents
	spent := p.Status.Budget.CostSpentCents
	within := true
	if cap > 0 {
		within = spent < cap
	}

	// Whitelist: BudgetBlocked, BillingHalt, and VerifyHalt, Status==True
	// only. Pre-allocate to 3 to bound payload and ensure []-not-null
	// serialization.
	now := time.Now()
	blocking := make([]projectCondition, 0, 3)
	for _, c := range p.Status.Conditions {
		if c.Status != metav1.ConditionTrue {
			continue
		}
		if c.Type != tidev1alpha3.ConditionBudgetBlocked &&
			c.Type != tidev1alpha3.ConditionBillingHalt &&
			c.Type != tidev1alpha3.ConditionVerifyHalt {
			continue
		}
		blocking = append(blocking, projectCondition{
			Type:    c.Type,
			Reason:  c.Reason,
			Message: c.Message,
			Age:     formatAge(now.Sub(c.LastTransitionTime.Time)),
		})
	}

	return projectSummary{
		TopologyMode: p.Spec.TopologyMode.Effective(),
		UID:          string(p.UID),
		Name:         p.Name,
		Namespace:    p.Namespace,
		Phase:        p.Status.Phase,
		Budget: budgetSummary{
			CapCents:     cap,
			CurrentSpend: spent,
			WithinBudget: within,
		},
		BlockingConditions: blocking,
	}
}

// writeJSON serializes `v` as JSON with the application/json content type
// and the given status code. Encoder.Encode is used (not Marshal) so the
// Go stdlib's HTML escape applies — `<` `>` `&` are escaped as `<`
// etc. on the way out. T-04-D1 XSS mitigation: any Project name with
// a literal `<script>` segment is rendered as escaped Unicode, never as
// a tag.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	// Encoder.SetEscapeHTML defaults to true; do NOT disable.
	if err := enc.Encode(v); err != nil {
		// At this point status code is already flushed; best we can do
		// is log via the package-level error path — but the handler's
		// logger isn't reachable here. Fall through; client sees a
		// truncated response, which the SSE/EventSource layer will
		// surface to operators via the connection-status pill.
		_ = err
	}
}

// writeError writes a JSON error body with the given status code.
func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, errorBody{Error: msg})
}

// ErrInvalidNamespace is returned by handlers that detect a malformed
// namespace query param. Reserved for future input-validation needs;
// today's handlers tolerate any string and let the apiserver reject.
var ErrInvalidNamespace = errors.New("invalid namespace query parameter")

// matchesReadLineage refuses explicit identity anchors that contradict the
// currently resolved Project or parent. A retained child of a deleted object must not enter its replacement's
// tree, totals or selection merely because names were reused.
func matchesReadLineage(obj metav1.Object, projectUID, parentKind, parentName, parentUID string) bool {
	if anchor := obj.GetLabels()[owner.LabelProjectUID]; projectUID != "" && anchor != "" && anchor != projectUID {
		return false
	}
	for _, ref := range obj.GetOwnerReferences() {
		if ref.Kind == parentKind || (ref.Controller != nil && *ref.Controller) {
			if ref.Kind != parentKind || ref.Name != parentName || (parentUID != "" && string(ref.UID) != parentUID) {
				return false
			}
		}
	}
	return true
}

// humanizeDuration formats a duration as "Xh Ym" / "Xm Ys" / "Xs"
// depending on magnitude. Always rounds to whole seconds (no
// sub-second precision — operators don't need millisecond noise).
func humanizeDuration(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	totalSeconds := int(d.Round(time.Second).Seconds())
	hours := totalSeconds / 3600
	minutes := (totalSeconds % 3600) / 60
	seconds := totalSeconds % 60
	switch {
	case hours > 0:
		return fmt.Sprintf("%dh %dm", hours, minutes)
	case minutes > 0:
		return fmt.Sprintf("%dm %ds", minutes, seconds)
	default:
		return fmt.Sprintf("%ds", seconds)
	}
}

// formatAge is the relative-time helper for Condition.LastTransitionTime.
// Same humanizeDuration shape, just clamped to >=0.
func formatAge(d time.Duration) string {
	return humanizeDuration(d)
}
