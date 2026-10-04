/*
Copyright 2026 TIDE Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0
*/

package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-logr/logr/testr"
	batchv1 "k8s.io/api/batch/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/otelai"
)

// newFakeClientForProjects builds the fake client newHandler wraps in a
// ProjectsHandler, factored out so tests that need to wrap it with an
// interceptor (Phase 62-17: the stalled-Jobs-informer degrade tests) reuse
// the exact same scheme setup instead of a second copy that could drift.
//
// Registers the client-go scheme alongside v1alpha3 (Phase 62-11:
// budget.SubtreeSpendIndex Lists batchv1.JobList, which needs batchv1
// registered — the fake client 500s the request otherwise).
func newFakeClientForProjects(t *testing.T, objs ...runtime.Object) client.WithWatch {
	t.Helper()
	scheme := runtime.NewScheme()
	if err := clientgoscheme.AddToScheme(scheme); err != nil {
		t.Fatalf("AddToScheme(client-go): %v", err)
	}
	if err := tidev1alpha3.AddToScheme(scheme); err != nil {
		t.Fatalf("AddToScheme: %v", err)
	}
	builder := fake.NewClientBuilder().WithScheme(scheme)
	for _, o := range objs {
		builder = builder.WithRuntimeObjects(o)
	}
	return builder.Build()
}

// newRouterFor mounts the same chi route tree newHandler uses, for tests
// that construct a ProjectsHandler directly (e.g. around an intercepted
// client or with a non-default field like SpendIndexTimeout set).
func newRouterFor(h *ProjectsHandler) http.Handler {
	r := chi.NewRouter()
	r.Route("/api/v1", func(r chi.Router) {
		r.Get("/projects", h.List)
		r.Get("/projects/{name}", h.Get)
	})
	return r
}

// newHandler returns a ProjectsHandler with a fake client populated with
// the given objects, plus a chi router mounted at /api/v1/projects... so
// tests exercise the full URL-param + query-param path.
func newHandler(t *testing.T, objs ...runtime.Object) (*ProjectsHandler, http.Handler) {
	t.Helper()
	h := &ProjectsHandler{Client: newFakeClientForProjects(t, objs...), Log: testr.New(t)}
	return h, newRouterFor(h)
}

// stalledJobsListClient wraps a base fake client with an interceptor that
// blocks *batchv1.JobList Lists until ctx is Done, mirroring the real Phase
// 62 UAT failure mode: a Jobs informer that cannot sync blocks a
// cache-backed List forever instead of returning an error. Every other List
// (the CRD types buildDetail also lists) delegates straight through.
func stalledJobsListClient(base client.WithWatch) client.WithWatch {
	return interceptor.NewClient(base, interceptor.Funcs{
		List: func(ctx context.Context, cl client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
			if _, ok := list.(*batchv1.JobList); ok {
				<-ctx.Done()
				return ctx.Err()
			}
			return cl.List(ctx, list, opts...)
		},
	})
}

// newProject is a minimal project factory.
func newProject(name, namespace, phase string) *tidev1alpha3.Project {
	return &tidev1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace},
		Spec: tidev1alpha3.ProjectSpec{SchemaRevision: "v1alpha3",
			TargetRepo: "https://example.com/repo.git",
			Budget:     tidev1alpha3.BudgetConfig{AbsoluteCapCents: 10000},
		},
		Status: tidev1alpha3.ProjectStatus{
			Phase: phase,
			Budget: tidev1alpha3.BudgetStatus{
				CostSpentCents: 100,
			},
		},
	}
}

// newMilestone is a minimal milestone factory.
func newMilestone(name, namespace, projectRef, phase string) *tidev1alpha3.Milestone {
	return &tidev1alpha3.Milestone{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace},
		Spec:       tidev1alpha3.MilestoneSpec{ProjectRef: projectRef},
		Status:     tidev1alpha3.MilestoneStatus{Phase: phase},
	}
}

// newPhase + newPlan are similar minimal factories.
func newPhase(name, namespace, milestoneRef, phase string) *tidev1alpha3.Phase {
	return &tidev1alpha3.Phase{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace},
		Spec:       tidev1alpha3.PhaseSpec{MilestoneRef: milestoneRef},
		Status:     tidev1alpha3.PhaseStatus{Phase: phase},
	}
}

func newPlan(name, namespace, phaseRef, phase string) *tidev1alpha3.Plan {
	return &tidev1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace},
		Spec:       tidev1alpha3.PlanSpec{PhaseRef: phaseRef},
		Status:     tidev1alpha3.PlanStatus{Phase: phase},
	}
}

// TestListProjectsReturnsAll covers behavior #1: GET /api/v1/projects
// against a fake client with 3 Projects returns a JSON array of length 3.
// Each entry carries name, namespace, phase, activeMilestoneCount, budget.
func TestListProjectsReturnsAll(t *testing.T) {
	objs := []runtime.Object{
		newProject("a", "default", "Running"),
		newProject("b", "default", "Pending"),
		newProject("c", "default", "Complete"),
		// Add a Milestone for project "a" so activeMilestoneCount > 0.
		newMilestone("a-m1", "default", "a", "Running"),
	}
	_, router := newHandler(t, objs...)

	srv := httptest.NewServer(router)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/v1/projects")
	if err != nil {
		t.Fatalf("GET /api/v1/projects: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}
	ct := resp.Header.Get("Content-Type")
	if !strings.HasPrefix(ct, "application/json") {
		t.Errorf("expected application/json; got %q", ct)
	}

	var got []map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("expected 3 projects, got %d", len(got))
	}

	// Each entry must carry the documented fields.
	for i, p := range got {
		for _, field := range []string{"name", "namespace", "phase", "activeMilestoneCount", "budget"} {
			if _, ok := p[field]; !ok {
				t.Errorf("project[%d] missing field %q (have %v)", i, field, p)
			}
		}
	}

	// Project "a" should report activeMilestoneCount=1 (the one Running
	// milestone). The other two should report 0.
	for _, p := range got {
		name := p["name"].(string)
		count := int(p["activeMilestoneCount"].(float64))
		switch name {
		case "a":
			if count != 1 {
				t.Errorf("project a: activeMilestoneCount=%d, want 1", count)
			}
		default:
			if count != 0 {
				t.Errorf("project %s: activeMilestoneCount=%d, want 0", name, count)
			}
		}
	}
}

// TestListProjectsNamespaceFilter covers behavior #2: ?namespace=foo
// filters; empty result is `[]` not null.
func TestListProjectsNamespaceFilter(t *testing.T) {
	_, router := newHandler(t,
		newProject("a", "ns-A", "Running"),
		newProject("b", "ns-B", "Running"),
	)

	srv := httptest.NewServer(router)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/v1/projects?namespace=ns-X")
	if err != nil {
		t.Fatalf("GET filtered: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}

	body, _ := io.ReadAll(resp.Body)
	// Empty-array sentinel: the body must contain a JSON array literal.
	trim := strings.TrimSpace(string(body))
	if trim != "[]" {
		t.Errorf("empty filter result: got %q, want '[]'", trim)
	}

	// Filter to ns-A: exactly 1 project.
	resp2, err := http.Get(srv.URL + "/api/v1/projects?namespace=ns-A")
	if err != nil {
		t.Fatalf("GET ns-A: %v", err)
	}
	defer resp2.Body.Close()
	var got []map[string]any
	if err := json.NewDecoder(resp2.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got) != 1 || got[0]["name"] != "a" {
		t.Errorf("ns-A filter: got %v", got)
	}
}

// TestGetProjectWithChildren covers behavior #3: GET .../projects/{name}
// returns a single Project with embedded Milestones + Phases + Plans
// arrays for the Planning DAG render.
func TestGetProjectWithChildren(t *testing.T) {
	_, router := newHandler(t,
		newProject("alpha", "default", "Running"),
		newMilestone("m1", "default", "alpha", "Running"),
		newMilestone("m2", "default", "alpha", "Succeeded"),
		newMilestone("orphan", "default", "other-project", "Running"),
		newPhase("p1", "default", "m1", "Running"),
		newPhase("p2", "default", "m1", "Pending"),
		newPhase("orphan-phase", "default", "wrong-milestone", "Running"),
		newPlan("pl1", "default", "p1", "Running"),
		newPlan("orphan-plan", "default", "wrong-phase", "Running"),
	)

	srv := httptest.NewServer(router)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/v1/projects/alpha?namespace=default")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}

	var got map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}

	if got["name"] != "alpha" {
		t.Errorf("name=%v, want alpha", got["name"])
	}

	milestones, _ := got["milestones"].([]any)
	if len(milestones) != 2 {
		t.Errorf("milestones len=%d, want 2 (m1 + m2; orphan excluded)", len(milestones))
	}

	phases, _ := got["phases"].([]any)
	if len(phases) != 2 {
		t.Errorf("phases len=%d, want 2 (p1 + p2; orphan-phase excluded)", len(phases))
	}

	plans, _ := got["plans"].([]any)
	if len(plans) != 1 {
		t.Errorf("plans len=%d, want 1 (pl1; orphan-plan excluded)", len(plans))
	}

	// activeMilestoneCount = 1 (m1 Running; m2 Succeeded is NOT active).
	if c, _ := got["activeMilestoneCount"].(float64); int(c) != 1 {
		t.Errorf("activeMilestoneCount=%v, want 1", got["activeMilestoneCount"])
	}
}

// TestGetProjectMissingReturns404 covers behavior #4: 404 JSON body for
// a missing project.
func TestGetProjectMissingReturns404(t *testing.T) {
	_, router := newHandler(t)
	srv := httptest.NewServer(router)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/v1/projects/nonexistent")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("expected 404, got %d", resp.StatusCode)
	}
	ct := resp.Header.Get("Content-Type")
	if !strings.HasPrefix(ct, "application/json") {
		t.Errorf("expected application/json error body; got %q", ct)
	}

	var body map[string]string
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body["error"] == "" {
		t.Errorf("expected non-empty error field, got %v", body)
	}
	if !strings.Contains(body["error"], "nonexistent") {
		t.Errorf("expected error to reference project name; got %q", body["error"])
	}
}

// TestResponseContentType covers behavior #6: 200 + 404 + 500 all use
// application/json; charset=utf-8.
func TestResponseContentType(t *testing.T) {
	_, router := newHandler(t, newProject("a", "default", "Running"))
	srv := httptest.NewServer(router)
	defer srv.Close()

	cases := []struct {
		name, url string
	}{
		{"list 200", "/api/v1/projects"},
		{"get 200", "/api/v1/projects/a?namespace=default"},
		{"get 404", "/api/v1/projects/missing"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp, err := http.Get(srv.URL + tc.url)
			if err != nil {
				t.Fatalf("%s: %v", tc.url, err)
			}
			defer resp.Body.Close()
			ct := resp.Header.Get("Content-Type")
			if ct != "application/json; charset=utf-8" {
				t.Errorf("%s: Content-Type=%q, want application/json; charset=utf-8", tc.name, ct)
			}
		})
	}
}

// TestXSSViaProjectName covers behavior #7 + T-04-D1 mitigation: when a
// Project's metadata.name contains `<script>...`, the JSON encoder
// escapes the angle brackets so the literal tag never appears in the
// response body (json.Encoder defaults to SetEscapeHTML=true).
func TestXSSViaProjectName(t *testing.T) {
	// kubectl wouldn't accept this name at admission, but the fake
	// client lets us assert the encoder's defense-in-depth behavior.
	xssName := "evil-name-with-script-tag"
	// Use a literal name field separately to inject the <script> via
	// JSON; the dashboard surface re-encodes via json.Encoder which
	// does the right thing.
	_, router := newHandler(t, &tidev1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: xssName, Namespace: "default"},
		Spec:       tidev1alpha3.ProjectSpec{SchemaRevision: "v1alpha3", TargetRepo: "https://example.com/r.git"},
		Status:     tidev1alpha3.ProjectStatus{Phase: "<script>alert(1)</script>"},
	})

	srv := httptest.NewServer(router)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/v1/projects")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)

	// json.Encoder.SetEscapeHTML defaults to true, so `<`, `>`, `&` are
	// emitted as the Unicode escape sequences `<`, `>`, `&`.
	// The literal `<script>` MUST NOT appear (browser would interpret it
	// if a downstream consumer treated the body as HTML).
	if strings.Contains(string(body), "<script>") {
		t.Errorf("XSS guard failed: literal <script> tag present in response body:\n%s",
			string(body))
	}
	// The escaped form is `<script>` — json.Encoder.SetEscapeHTML
	// emits Unicode escape sequences for `<` `>` `&`, not HTML entities.
	// The JSON body literally contains the 12 ASCII characters
	// `<script>` (backslash + u + four hex digits).
	// `<script>` in a regular Go string is the 12 ASCII characters
	// the JSON encoder writes: backslash, u, 0, 0, 3, c, s, c, r, i, p, t,
	// backslash, u, 0, 0, 3, e.
	if !strings.Contains(string(body), "\\u003cscript\\u003e") {
		t.Errorf("expected escaped \\u003cscript\\u003e sequence in body; got:\n%s",
			string(body))
	}
}

// TestBudgetSummary covers the budget field shape: capCents + currentSpend
// + withinBudget derived predicate.
func TestBudgetSummary(t *testing.T) {
	p := newProject("p1", "default", "Running")
	p.Spec.Budget.AbsoluteCapCents = 10000
	p.Status.Budget.CostSpentCents = 5000

	overP := newProject("p2", "default", "Running")
	overP.Spec.Budget.AbsoluteCapCents = 10000
	overP.Status.Budget.CostSpentCents = 12000

	uncappedP := newProject("p3", "default", "Running")
	uncappedP.Spec.Budget.AbsoluteCapCents = 0 // no cap
	uncappedP.Status.Budget.CostSpentCents = 99999

	_, router := newHandler(t, p, overP, uncappedP)
	srv := httptest.NewServer(router)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/v1/projects")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()

	var got []map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	byName := make(map[string]map[string]any)
	for _, p := range got {
		byName[p["name"].(string)] = p["budget"].(map[string]any)
	}

	if w := byName["p1"]["withinBudget"]; w != true {
		t.Errorf("p1 (5000 < 10000): withinBudget=%v, want true", w)
	}
	if w := byName["p2"]["withinBudget"]; w != false {
		t.Errorf("p2 (12000 > 10000): withinBudget=%v, want false", w)
	}
	if w := byName["p3"]["withinBudget"]; w != true {
		t.Errorf("p3 (cap=0 = uncapped): withinBudget=%v, want true", w)
	}
}

// TestGetProjectWithoutNamespaceParamFindsAcrossNamespaces covers SC-7:
// GET /api/v1/projects/{name} without a ?namespace= query param must find a
// project that lives in a non-default namespace (e.g. tide-sample-medium).
// Before the fix, the handler defaulted namespace="default" and 404'd.
// After the fix, a cross-namespace List finds the first matching project by
// name and returns its full detail with HTTP 200.
func TestGetProjectWithoutNamespaceParamFindsAcrossNamespaces(t *testing.T) {
	_, router := newHandler(t,
		newProject("medium-project", "tide-sample-medium", "Running"),
	)

	srv := httptest.NewServer(router)
	defer srv.Close()

	// No ?namespace= query param — exercises the cross-namespace fallback.
	resp, err := http.Get(srv.URL + "/api/v1/projects/medium-project")
	if err != nil {
		t.Fatalf("GET medium-project (no namespace param): %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("expected 200, got %d; body: %s", resp.StatusCode, body)
	}

	var got map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if got["name"] != "medium-project" {
		t.Errorf("name=%v, want medium-project", got["name"])
	}
	if got["namespace"] != "tide-sample-medium" {
		t.Errorf("namespace=%v, want tide-sample-medium", got["namespace"])
	}
}

// TestBlockingConditionsTrueBudgetBlocked — behavior #1: a Project with a
// True BudgetBlocked condition exposes it under blockingConditions in both
// GET /api/v1/projects (list) and GET /api/v1/projects/{name} (detail).
// The entry carries type/reason/message verbatim and a non-empty age string.
func TestBlockingConditionsTrueBudgetBlocked(t *testing.T) {
	msg := "Cost spent 10100 cents (+ 220 reserved) exceeds cap 10000 cents; dispatch halted project-wide"
	p := newProject("alpha", "default", "Running")
	p.Status.Conditions = []metav1.Condition{
		{
			Type:               "BudgetBlocked",
			Status:             metav1.ConditionTrue,
			Reason:             "BudgetCapReached",
			Message:            msg,
			LastTransitionTime: metav1.Now(),
		},
	}
	_, router := newHandler(t, p)
	srv := httptest.NewServer(router)
	defer srv.Close()

	// List endpoint
	respList, err := http.Get(srv.URL + "/api/v1/projects")
	if err != nil {
		t.Fatalf("GET /api/v1/projects: %v", err)
	}
	defer respList.Body.Close()
	var list []map[string]any
	if err := json.NewDecoder(respList.Body).Decode(&list); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("expected 1 project, got %d", len(list))
	}
	bc := assertBlockingConditions(t, list[0], 1)
	assertConditionEntry(t, bc[0], "BudgetBlocked", "BudgetCapReached", msg)

	// Detail endpoint
	respGet, err := http.Get(srv.URL + "/api/v1/projects/alpha?namespace=default")
	if err != nil {
		t.Fatalf("GET /api/v1/projects/alpha: %v", err)
	}
	defer respGet.Body.Close()
	var detail map[string]any
	if err := json.NewDecoder(respGet.Body).Decode(&detail); err != nil {
		t.Fatalf("decode detail: %v", err)
	}
	bc2 := assertBlockingConditions(t, detail, 1)
	assertConditionEntry(t, bc2[0], "BudgetBlocked", "BudgetCapReached", msg)
}

// TestBlockingConditionsFalseStatusExcluded — behavior #2: a Status=False
// BudgetBlocked condition is EXCLUDED (recovered caps disappear from payload).
func TestBlockingConditionsFalseStatusExcluded(t *testing.T) {
	p := newProject("alpha", "default", "Running")
	p.Status.Conditions = []metav1.Condition{
		{
			Type:               "BudgetBlocked",
			Status:             metav1.ConditionFalse,
			Reason:             "BudgetOK",
			Message:            "budget recovered",
			LastTransitionTime: metav1.Now(),
		},
	}
	_, router := newHandler(t, p)
	srv := httptest.NewServer(router)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/v1/projects")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()
	var list []map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		t.Fatalf("decode: %v", err)
	}
	assertBlockingConditions(t, list[0], 0)
}

// TestBlockingConditionsNonWhitelistedTypeExcluded — behavior #3: a
// Status=True condition of a non-whitelisted type (e.g. "Ready") is EXCLUDED.
func TestBlockingConditionsNonWhitelistedTypeExcluded(t *testing.T) {
	p := newProject("alpha", "default", "Running")
	p.Status.Conditions = []metav1.Condition{
		{
			Type:               "Ready",
			Status:             metav1.ConditionTrue,
			Reason:             "AsExpected",
			Message:            "all good",
			LastTransitionTime: metav1.Now(),
		},
	}
	_, router := newHandler(t, p)
	srv := httptest.NewServer(router)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/v1/projects")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()
	var list []map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		t.Fatalf("decode: %v", err)
	}
	assertBlockingConditions(t, list[0], 0)
}

// TestBlockingConditionsEmptyIsNotNull — behavior #4: a Project with no
// matching conditions serializes the literal JSON fragment
// "blockingConditions":[] (assert on raw body — never null).
func TestBlockingConditionsEmptyIsNotNull(t *testing.T) {
	p := newProject("alpha", "default", "Running")
	// No conditions at all.
	_, router := newHandler(t, p)
	srv := httptest.NewServer(router)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/v1/projects")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(body), `"blockingConditions":[]`) {
		t.Errorf("expected literal \"blockingConditions\":[] in body; got:\n%s", string(body))
	}
}

// TestBlockingConditionsBothWhitelistedTypes — behavior #5: simultaneous True
// BudgetBlocked AND True BillingHalt yields exactly 2 entries.
func TestBlockingConditionsBothWhitelistedTypes(t *testing.T) {
	p := newProject("alpha", "default", "Running")
	p.Status.Conditions = []metav1.Condition{
		{
			Type:               "BudgetBlocked",
			Status:             metav1.ConditionTrue,
			Reason:             "BudgetCapReached",
			Message:            "cap exceeded",
			LastTransitionTime: metav1.Now(),
		},
		{
			Type:               "BillingHalt",
			Status:             metav1.ConditionTrue,
			Reason:             "CreditExhausted",
			Message:            "provider credits exhausted",
			LastTransitionTime: metav1.Now(),
		},
	}
	_, router := newHandler(t, p)
	srv := httptest.NewServer(router)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/v1/projects")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()
	var list []map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		t.Fatalf("decode: %v", err)
	}
	assertBlockingConditions(t, list[0], 2)
}

// TestBlockingConditionsTrueVerifyHalt covers Phase 53 D-09: a Project with
// a True VerifyHalt condition exposes it under blockingConditions with the
// message verbatim (the entire D-09 server half — the whitelist admits
// ConditionVerifyHalt alongside BudgetBlocked/BillingHalt).
func TestBlockingConditionsTrueVerifyHalt(t *testing.T) {
	msg := "verify loop exhausted maxIterations without an APPROVED evaluation"
	p := newProject("alpha", "default", "Running")
	p.Status.Conditions = []metav1.Condition{
		{
			Type:               "VerifyHalt",
			Status:             metav1.ConditionTrue,
			Reason:             "VerifyExhausted",
			Message:            msg,
			LastTransitionTime: metav1.Now(),
		},
	}
	_, router := newHandler(t, p)
	srv := httptest.NewServer(router)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/v1/projects")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()
	var list []map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		t.Fatalf("decode: %v", err)
	}
	bc := assertBlockingConditions(t, list[0], 1)
	assertConditionEntry(t, bc[0], "VerifyHalt", "VerifyExhausted", msg)
}

// TestBlockingConditionsFalseVerifyHaltExcluded covers the Status==True
// filter preserved for the new whitelist entry: a Status=False VerifyHalt
// condition is excluded.
func TestBlockingConditionsFalseVerifyHaltExcluded(t *testing.T) {
	p := newProject("alpha", "default", "Running")
	p.Status.Conditions = []metav1.Condition{
		{
			Type:               "VerifyHalt",
			Status:             metav1.ConditionFalse,
			Reason:             "VerifyRecovered",
			Message:            "verify loop resumed",
			LastTransitionTime: metav1.Now(),
		},
	}
	_, router := newHandler(t, p)
	srv := httptest.NewServer(router)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/v1/projects")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()
	var list []map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		t.Fatalf("decode: %v", err)
	}
	assertBlockingConditions(t, list[0], 0)
}

// assertBlockingConditions verifies the blockingConditions field is present,
// is an array (never null), and has the expected length. Returns the entries.
func assertBlockingConditions(t *testing.T, proj map[string]any, wantLen int) []map[string]any {
	t.Helper()
	raw, ok := proj["blockingConditions"]
	if !ok {
		t.Fatalf("missing blockingConditions field; have %v", proj)
	}
	if raw == nil {
		t.Fatal("blockingConditions is null, want []")
	}
	arr, ok := raw.([]any)
	if !ok {
		t.Fatalf("blockingConditions is not an array: %T %v", raw, raw)
	}
	if len(arr) != wantLen {
		t.Errorf("blockingConditions len=%d, want %d; entries: %v", len(arr), wantLen, arr)
	}
	out := make([]map[string]any, 0, len(arr))
	for _, e := range arr {
		m, ok := e.(map[string]any)
		if !ok {
			t.Errorf("blockingConditions entry is not a map: %T", e)
			continue
		}
		out = append(out, m)
	}
	return out
}

// assertConditionEntry checks type/reason/message are verbatim and age is non-empty.
func assertConditionEntry(t *testing.T, entry map[string]any, wantType, wantReason, wantMessage string) {
	t.Helper()
	if entry["type"] != wantType {
		t.Errorf("condition type=%v, want %q", entry["type"], wantType)
	}
	if entry["reason"] != wantReason {
		t.Errorf("condition reason=%v, want %q", entry["reason"], wantReason)
	}
	if entry["message"] != wantMessage {
		t.Errorf("condition message=%v, want %q", entry["message"], wantMessage)
	}
	if age, _ := entry["age"].(string); age == "" {
		t.Errorf("condition age is empty, want non-empty relative time string")
	}
}

// TestListProjectsActiveMilestoneCountCrossNamespace is the WR-10 regression
// test: projects in different namespaces that happen to share a name must
// NOT cross-contaminate each other's activeMilestoneCount via the hoisted
// MilestoneList. Before the fix the per-project countActiveMilestones
// listed by namespace, so name-collisions did NOT bleed; after the fix the
// activeByProject map keys on (namespace, name) — this test guards that
// keying.
func TestListProjectsActiveMilestoneCountCrossNamespace(t *testing.T) {
	_, router := newHandler(t,
		newProject("alpha", "ns-A", "Running"),
		newProject("alpha", "ns-B", "Running"),
		newMilestone("a-m-running", "ns-A", "alpha", "Running"),
		newMilestone("a-m-succeeded", "ns-A", "alpha", "Succeeded"), // excluded
		newMilestone("b-m-pending", "ns-B", "alpha", "Pending"),
		newMilestone("b-m-running", "ns-B", "alpha", "Running"),
	)

	srv := httptest.NewServer(router)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/v1/projects")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}

	var got []map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("expected 2 projects, got %d", len(got))
	}

	// Index by composite key so same-name distinct-namespace projects
	// are unambiguously addressable in assertions.
	byKey := make(map[string]int)
	for _, p := range got {
		key := p["namespace"].(string) + "/" + p["name"].(string)
		byKey[key] = int(p["activeMilestoneCount"].(float64))
	}
	if byKey["ns-A/alpha"] != 1 {
		t.Errorf("ns-A/alpha activeMilestoneCount=%d, want 1 (Running only; Succeeded excluded)", byKey["ns-A/alpha"])
	}
	if byKey["ns-B/alpha"] != 2 {
		t.Errorf("ns-B/alpha activeMilestoneCount=%d, want 2 (Pending + Running)", byKey["ns-B/alpha"])
	}
}

// TestGetProjectTraceIdentityPopulated covers Phase 46 OBS-04 / D-11: a
// Project with a UID and populated {Level}TraceSpanID status fields on
// itself and its Milestone/Phase/Plan children yields a deterministic
// traceId (same UID resolved twice → same hex) on projectDetail plus
// traceSpanId on the detail and on each childRef.
func TestGetProjectTraceIdentityPopulated(t *testing.T) {
	p := newProject("alpha", "default", "Running")
	p.UID = types.UID("550e8400-e29b-41d4-a716-446655440000")
	p.Status.ProjectTraceSpanID = "aaaaaaaaaaaaaaaa"

	m := newMilestone("m1", "default", "alpha", "Running")
	m.Status.MilestoneTraceSpanID = "bbbbbbbbbbbbbbbb"

	ph := newPhase("p1", "default", "m1", "Running")
	ph.Status.PhaseTraceSpanID = "cccccccccccccccc"

	pl := newPlan("pl1", "default", "p1", "Running")
	pl.Status.PlanTraceSpanID = "dddddddddddddddd"

	_, router := newHandler(t, p, m, ph, pl)
	srv := httptest.NewServer(router)
	defer srv.Close()

	wantTraceID, err := otelai.TraceIDFromUID(string(p.UID))
	if err != nil {
		t.Fatalf("TraceIDFromUID: %v", err)
	}

	fetch := func() projectDetail {
		t.Helper()
		resp, err := http.Get(srv.URL + "/api/v1/projects/alpha?namespace=default")
		if err != nil {
			t.Fatalf("GET: %v", err)
		}
		defer resp.Body.Close()
		var detail projectDetail
		if err := json.NewDecoder(resp.Body).Decode(&detail); err != nil {
			t.Fatalf("decode: %v", err)
		}
		return detail
	}

	detail := fetch()
	if detail.TraceID != wantTraceID.String() {
		t.Errorf("TraceID=%q want %q", detail.TraceID, wantTraceID.String())
	}
	if detail.TraceSpanID != "aaaaaaaaaaaaaaaa" {
		t.Errorf("TraceSpanID=%q want aaaaaaaaaaaaaaaa", detail.TraceSpanID)
	}

	// Deterministic derivation: same UID resolved twice yields the same hex.
	detail2 := fetch()
	if detail2.TraceID != detail.TraceID {
		t.Errorf("TraceID not deterministic: first=%q second=%q", detail.TraceID, detail2.TraceID)
	}

	byName := make(map[string]childRef)
	for _, c := range detail.Milestones {
		byName[c.Name] = c
	}
	for _, c := range detail.Phases {
		byName[c.Name] = c
	}
	for _, c := range detail.Plans {
		byName[c.Name] = c
	}
	if got := byName["m1"].TraceSpanID; got != "bbbbbbbbbbbbbbbb" {
		t.Errorf("milestone m1 TraceSpanID=%q want bbbbbbbbbbbbbbbb", got)
	}
	if got := byName["p1"].TraceSpanID; got != "cccccccccccccccc" {
		t.Errorf("phase p1 TraceSpanID=%q want cccccccccccccccc", got)
	}
	if got := byName["pl1"].TraceSpanID; got != "dddddddddddddddd" {
		t.Errorf("plan pl1 TraceSpanID=%q want dddddddddddddddd", got)
	}
}

// TestGetProjectTraceIdentityEmptyOmitted covers the D-11 omitempty
// contract: a Project with no UID (the fake client's zero-value default)
// and no {Level}TraceSpanID status fields set yields the trace-identity
// JSON keys omitted entirely — not present as "", not fabricated.
func TestGetProjectTraceIdentityEmptyOmitted(t *testing.T) {
	_, router := newHandler(t,
		newProject("alpha", "default", "Running"),
		newMilestone("m1", "default", "alpha", "Running"),
	)
	srv := httptest.NewServer(router)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/v1/projects/alpha?namespace=default")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()

	var raw map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if _, ok := raw["traceId"]; ok {
		t.Errorf("traceId present in JSON, want omitted (omitempty)")
	}
	if _, ok := raw["traceSpanId"]; ok {
		t.Errorf("traceSpanId present in JSON, want omitted (omitempty)")
	}

	milestones, _ := raw["milestones"].([]any)
	if len(milestones) != 1 {
		t.Fatalf("milestones len=%d want 1", len(milestones))
	}
	m0, _ := milestones[0].(map[string]any)
	if _, ok := m0["traceSpanId"]; ok {
		t.Errorf("childRef traceSpanId present in JSON, want omitted (omitempty)")
	}
}

// --- Node-scoped blocking conditions + budget envelope (Phase 62-11, OVR-01/02/03) ---

// newTask is a minimal Task factory carrying the LoopStatus.CostCents field
// SubtreeSpendIndex sums for settled figures.
func newTask(name, namespace, planRef string, costCents int64) *tidev1alpha3.Task {
	return &tidev1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace, UID: types.UID("uid-" + name)},
		Spec:       tidev1alpha3.TaskSpec{PlanRef: planRef},
		Status: tidev1alpha3.TaskStatus{
			LoopStatus: tidev1alpha3.LoopStatus{CostCents: costCents},
		},
	}
}

// trueCondition builds a metav1.Condition with Status=True, the shape
// nodeBlockingConditions filters on.
func trueCondition(condType, reason, message string) metav1.Condition {
	return metav1.Condition{
		Type:               condType,
		Status:             metav1.ConditionTrue,
		Reason:             reason,
		Message:            message,
		LastTransitionTime: metav1.Now(),
	}
}

// TestChildBlockingConditionsWhitelistIncludesRescopeHoldAndBudgetExhausted
// covers the plan's behavior #1: a Phase carrying BudgetExhausted appears in
// its childRef.blockingConditions with type/reason/message verbatim/age —
// the same four fields the project-level array uses. A Milestone carrying
// RescopeHold gets the same treatment.
func TestChildBlockingConditionsWhitelistIncludesRescopeHoldAndBudgetExhausted(t *testing.T) {
	msg := "resource envelope exhausted; dispatch parked under this subtree"
	p := newProject("alpha", "default", "Running")
	m := newMilestone("m1", "default", "alpha", "Running")
	m.Status.Conditions = []metav1.Condition{trueCondition("RescopeHold", "GoalRevised", "re-planning under new goal")}
	ph := newPhase("p1", "default", "m1", "Running")
	ph.Status.Conditions = []metav1.Condition{trueCondition("BudgetExhausted", "SubtreeBudgetExhausted", msg)}

	_, router := newHandler(t, p, m, ph)
	srv := httptest.NewServer(router)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/v1/projects/alpha?namespace=default")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()
	var detail projectDetail
	if err := json.NewDecoder(resp.Body).Decode(&detail); err != nil {
		t.Fatalf("decode: %v", err)
	}

	if len(detail.Milestones) != 1 || len(detail.Milestones[0].BlockingConditions) != 1 {
		t.Fatalf("milestone blockingConditions: got %+v", detail.Milestones)
	}
	mc := detail.Milestones[0].BlockingConditions[0]
	if mc.Type != "RescopeHold" || mc.Reason != "GoalRevised" || mc.Message != "re-planning under new goal" || mc.Age == "" {
		t.Errorf("milestone condition mismatch: %+v", mc)
	}

	if len(detail.Phases) != 1 || len(detail.Phases[0].BlockingConditions) != 1 {
		t.Fatalf("phase blockingConditions: got %+v", detail.Phases)
	}
	pc := detail.Phases[0].BlockingConditions[0]
	if pc.Type != "BudgetExhausted" || pc.Reason != "SubtreeBudgetExhausted" || pc.Message != msg || pc.Age == "" {
		t.Errorf("phase condition mismatch: %+v", pc)
	}
}

// TestChildBlockingConditionsWhitelistExcludesUnrelatedCondition covers the
// plan's behavior #2: a Phase carrying an unrelated True condition (e.g.
// Ready) does NOT appear in blockingConditions — the whitelist holds.
func TestChildBlockingConditionsWhitelistExcludesUnrelatedCondition(t *testing.T) {
	p := newProject("alpha", "default", "Running")
	m := newMilestone("m1", "default", "alpha", "Running")
	ph := newPhase("p1", "default", "m1", "Running")
	ph.Status.Conditions = []metav1.Condition{trueCondition("Ready", "AllTasksComplete", "phase is ready")}

	_, router := newHandler(t, p, m, ph)
	srv := httptest.NewServer(router)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/v1/projects/alpha?namespace=default")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()
	var raw map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		t.Fatalf("decode: %v", err)
	}

	phases, _ := raw["phases"].([]any)
	if len(phases) != 1 {
		t.Fatalf("phases len=%d, want 1", len(phases))
	}
	ph0, _ := phases[0].(map[string]any)
	if _, ok := ph0["blockingConditions"]; ok {
		t.Errorf("blockingConditions present for a non-whitelisted-only condition set, want omitted; got %v", ph0["blockingConditions"])
	}
}

// TestChildBlockingConditionsFalseStatusExcluded proves a False-status
// whitelisted condition type does not surface as blocking (mirrors the
// project-level Status==True gate).
func TestChildBlockingConditionsFalseStatusExcluded(t *testing.T) {
	p := newProject("alpha", "default", "Running")
	m := newMilestone("m1", "default", "alpha", "Running")
	m.Status.Conditions = []metav1.Condition{
		{Type: "RescopeHold", Status: metav1.ConditionFalse, Reason: "Cleared", Message: "resumed", LastTransitionTime: metav1.Now()},
	}

	_, router := newHandler(t, p, m)
	srv := httptest.NewServer(router)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/v1/projects/alpha?namespace=default")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()
	var detail projectDetail
	if err := json.NewDecoder(resp.Body).Decode(&detail); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(detail.Milestones) != 1 || len(detail.Milestones[0].BlockingConditions) != 0 {
		t.Errorf("expected zero blockingConditions for a False-status condition; got %+v", detail.Milestones)
	}
}

// TestEnvelopeSetOnMilestoneAndPhase covers the plan's behavior #3: a
// Milestone/Phase with spec.budget set carries an envelope object with all
// three figures, derived server-side from the SubtreeSpendIndex.
func TestEnvelopeSetOnMilestoneAndPhase(t *testing.T) {
	p := newProject("alpha", "default", "Running")
	m := newMilestone("m1", "default", "alpha", "Running")
	m.Spec.Budget = &tidev1alpha3.BudgetEnvelope{AllocatedCents: 5000}
	ph := newPhase("p1", "default", "m1", "Running")
	ph.Spec.Budget = &tidev1alpha3.BudgetEnvelope{AllocatedCents: 2000}
	pl := newPlan("pl1", "default", "p1", "Running")
	tsk := newTask("t1", "default", "pl1", 700)

	_, router := newHandler(t, p, m, ph, pl, tsk)
	srv := httptest.NewServer(router)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/v1/projects/alpha?namespace=default")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()
	var detail projectDetail
	if err := json.NewDecoder(resp.Body).Decode(&detail); err != nil {
		t.Fatalf("decode: %v", err)
	}

	if len(detail.Milestones) != 1 || detail.Milestones[0].Envelope == nil {
		t.Fatalf("expected milestone envelope present; got %+v", detail.Milestones)
	}
	if got := detail.Milestones[0].Envelope; got.AllocatedCents != 5000 || got.SettledCents != 700 {
		t.Errorf("milestone envelope=%+v, want allocated=5000 settled=700", got)
	}

	if len(detail.Phases) != 1 || detail.Phases[0].Envelope == nil {
		t.Fatalf("expected phase envelope present; got %+v", detail.Phases)
	}
	if got := detail.Phases[0].Envelope; got.AllocatedCents != 2000 || got.SettledCents != 700 {
		t.Errorf("phase envelope=%+v, want allocated=2000 settled=700", got)
	}
}

// TestEnvelopeUnsetOmitsTheKey covers the plan's D-62-11c contract: a
// Milestone/Phase with no spec.budget set carries no `envelope` key at all
// (never a zeroed {0,0,0} object).
func TestEnvelopeUnsetOmitsTheKey(t *testing.T) {
	p := newProject("alpha", "default", "Running")
	m := newMilestone("m1", "default", "alpha", "Running") // Spec.Budget left nil
	ph := newPhase("p1", "default", "m1", "Running")       // Spec.Budget left nil

	_, router := newHandler(t, p, m, ph)
	srv := httptest.NewServer(router)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/v1/projects/alpha?namespace=default")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()
	var raw map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		t.Fatalf("decode: %v", err)
	}

	milestones, _ := raw["milestones"].([]any)
	m0, _ := milestones[0].(map[string]any)
	if _, ok := m0["envelope"]; ok {
		t.Errorf("milestone envelope present with no spec.budget set, want omitted; got %v", m0["envelope"])
	}
	phases, _ := raw["phases"].([]any)
	ph0, _ := phases[0].(map[string]any)
	if _, ok := ph0["envelope"]; ok {
		t.Errorf("phase envelope present with no spec.budget set, want omitted; got %v", ph0["envelope"])
	}
}

// TestPlanHasNoEnvelope covers the plan's behavior: a Plan never carries an
// envelope key (envelopes are Milestone/Phase only, OVR-03) — even when the
// Plan's ancestor Phase has a budget set.
func TestPlanHasNoEnvelope(t *testing.T) {
	p := newProject("alpha", "default", "Running")
	m := newMilestone("m1", "default", "alpha", "Running")
	ph := newPhase("p1", "default", "m1", "Running")
	ph.Spec.Budget = &tidev1alpha3.BudgetEnvelope{AllocatedCents: 2000}
	pl := newPlan("pl1", "default", "p1", "Running")

	_, router := newHandler(t, p, m, ph, pl)
	srv := httptest.NewServer(router)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/v1/projects/alpha?namespace=default")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()
	var raw map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		t.Fatalf("decode: %v", err)
	}

	plans, _ := raw["plans"].([]any)
	if len(plans) != 1 {
		t.Fatalf("plans len=%d, want 1", len(plans))
	}
	pl0, _ := plans[0].(map[string]any)
	if _, ok := pl0["envelope"]; ok {
		t.Errorf("Plan carries an envelope key, want never present (OVR-03); got %v", pl0["envelope"])
	}
}

// TestNoOversightStatePayloadUnchanged covers the plan's byte-identity
// contract: for a project with no oversight state (no conditions, no
// budget envelopes set anywhere), the existing projectSummary/budgetSummary
// shapes and childRef shapes are unchanged from the pre-Phase-62-11 payload
// — no new keys appear anywhere.
func TestNoOversightStatePayloadUnchanged(t *testing.T) {
	p := newProject("alpha", "default", "Running")
	m := newMilestone("m1", "default", "alpha", "Running")
	ph := newPhase("p1", "default", "m1", "Running")
	pl := newPlan("pl1", "default", "p1", "Running")

	_, router := newHandler(t, p, m, ph, pl)
	srv := httptest.NewServer(router)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/v1/projects/alpha?namespace=default")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()
	var raw map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		t.Fatalf("decode: %v", err)
	}

	// Top-level project fields untouched.
	for _, field := range []string{"name", "namespace", "phase", "activeMilestoneCount", "budget", "blockingConditions", "milestones", "phases", "plans"} {
		if _, ok := raw[field]; !ok {
			t.Errorf("missing pre-existing field %q", field)
		}
	}

	for _, group := range []string{"milestones", "phases", "plans"} {
		items, _ := raw[group].([]any)
		if len(items) != 1 {
			t.Fatalf("%s len=%d, want 1", group, len(items))
		}
		entry, _ := items[0].(map[string]any)
		for _, newField := range []string{"blockingConditions", "envelope"} {
			if _, ok := entry[newField]; ok {
				t.Errorf("%s[0] carries new field %q with no oversight state set, want omitted; got %v", group, newField, entry)
			}
		}
		for _, field := range []string{"name", "namespace", "phase", "parent"} {
			if _, ok := entry[field]; !ok {
				t.Errorf("%s[0] missing pre-existing field %q", group, field)
			}
		}
	}
}

// TestNoRefundKeyInPayload covers D-16/62-UI-SPEC's explicit exclusion:
// refunds live on spans only, never in a GET payload — no `refund` key
// appears anywhere in the marshalled response, even with oversight state
// present.
func TestNoRefundKeyInPayload(t *testing.T) {
	p := newProject("alpha", "default", "Running")
	m := newMilestone("m1", "default", "alpha", "Running")
	m.Spec.Budget = &tidev1alpha3.BudgetEnvelope{AllocatedCents: 5000}
	m.Status.Conditions = []metav1.Condition{trueCondition("RescopeHold", "GoalRevised", "re-planning")}
	ph := newPhase("p1", "default", "m1", "Running")
	ph.Spec.Budget = &tidev1alpha3.BudgetEnvelope{AllocatedCents: 2000}
	ph.Status.Conditions = []metav1.Condition{trueCondition("BudgetExhausted", "SubtreeBudgetExhausted", "envelope exhausted")}

	_, router := newHandler(t, p, m, ph)
	srv := httptest.NewServer(router)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/v1/projects/alpha?namespace=default")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if strings.Contains(strings.ToLower(string(body)), "refund") {
		t.Errorf("response body contains a refund key/value, want none:\n%s", string(body))
	}
}

// --- Bounded fail-open spend index (Phase 62-17, T-62-17-02) ---
//
// The Phase 62 UAT blocker: buildDetail's SubtreeSpendIndex call runs
// through the cache-backed client, and a List against an informer that
// cannot sync (e.g. an RBAC regression) blocks on cache-sync forever rather
// than returning an error — turning a missing read permission into a dead
// endpoint instead of a degraded response. These tests pin the fix: a
// bounded per-request timeout makes the pre-existing `spendIdx = nil` error
// branch in buildDetail reachable.

// TestGetProjectDetail_JobsInformerStalled_DegradesToEnvelopesOmitted is the
// core regression: a stalled Jobs informer must degrade the response to
// envelopes-omitted, not hang the whole detail surface.
func TestGetProjectDetail_JobsInformerStalled_DegradesToEnvelopesOmitted(t *testing.T) {
	p := newProject("alpha", "default", "Running")
	m := newMilestone("m1", "default", "alpha", "Running")
	m.Spec.Budget = &tidev1alpha3.BudgetEnvelope{AllocatedCents: 5000}
	ph := newPhase("p1", "default", "m1", "Running")
	ph.Spec.Budget = &tidev1alpha3.BudgetEnvelope{AllocatedCents: 2000}

	base := newFakeClientForProjects(t, p, m, ph)
	h := &ProjectsHandler{
		Client:            stalledJobsListClient(base),
		Log:               testr.New(t),
		SpendIndexTimeout: 50 * time.Millisecond,
	}
	router := newRouterFor(h)

	srv := httptest.NewServer(router)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/v1/projects/alpha?namespace=default")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status=%d, want 200", resp.StatusCode)
	}

	var raw map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		t.Fatalf("decode: %v", err)
	}

	milestones, _ := raw["milestones"].([]any)
	if len(milestones) != 1 {
		t.Fatalf("milestones len=%d, want 1", len(milestones))
	}
	m0, _ := milestones[0].(map[string]any)
	if got := m0["name"]; got != "m1" {
		t.Errorf("milestone name=%v, want m1", got)
	}
	if _, ok := m0["envelope"]; ok {
		t.Errorf("milestone envelope present with a stalled Jobs informer, want omitted; got %v", m0["envelope"])
	}

	phases, _ := raw["phases"].([]any)
	if len(phases) != 1 {
		t.Fatalf("phases len=%d, want 1", len(phases))
	}
	ph0, _ := phases[0].(map[string]any)
	if got := ph0["name"]; got != "p1" {
		t.Errorf("phase name=%v, want p1", got)
	}
	if _, ok := ph0["envelope"]; ok {
		t.Errorf("phase envelope present with a stalled Jobs informer, want omitted; got %v", ph0["envelope"])
	}
}

// TestGetProjectDetail_JobsInformerStalled_ReturnsWithinBudget is the
// assertion that fails today: without a bound, the stalled List blocks
// buildDetail forever and the request never completes.
func TestGetProjectDetail_JobsInformerStalled_ReturnsWithinBudget(t *testing.T) {
	p := newProject("alpha", "default", "Running")
	base := newFakeClientForProjects(t, p)
	h := &ProjectsHandler{
		Client:            stalledJobsListClient(base),
		Log:               testr.New(t),
		SpendIndexTimeout: 50 * time.Millisecond,
	}
	router := newRouterFor(h)

	srv := httptest.NewServer(router)
	defer srv.Close()

	httpClient := &http.Client{Timeout: 2 * time.Second}
	start := time.Now()
	resp, err := httpClient.Get(srv.URL + "/api/v1/projects/alpha?namespace=default")
	if err != nil {
		t.Fatalf("GET: %v (did not return within the 2s client timeout)", err)
	}
	defer resp.Body.Close()
	if elapsed := time.Since(start); elapsed >= 2*time.Second {
		t.Errorf("request took %s, want well under 2s", elapsed)
	}
	if resp.StatusCode != http.StatusOK {
		t.Errorf("status=%d, want 200", resp.StatusCode)
	}
}

// TestGetProjectDetail_JobsReaderBypassesStalledInformerCache pins the WR-01
// root fix: the Jobs List rides h.JobsReader (production: the manager's
// direct APIReader) instead of the cache-backed Client, so a Jobs informer
// that cannot sync — the Phase 62 UAT failure mode — costs NOTHING: no
// informer ever starts, the cache-sync-gated liveness/readiness probes never
// flip, and the envelope figures stay PRESENT because the direct read never
// touches the cache. The Client here stalls every JobList forever; only a
// Jobs read routed through JobsReader can produce an envelope.
func TestGetProjectDetail_JobsReaderBypassesStalledInformerCache(t *testing.T) {
	p := newProject("alpha", "default", "Running")
	m := newMilestone("m1", "default", "alpha", "Running")
	m.Spec.Budget = &tidev1alpha3.BudgetEnvelope{AllocatedCents: 5000}

	base := newFakeClientForProjects(t, p, m)
	h := &ProjectsHandler{
		Client:            stalledJobsListClient(base),
		JobsReader:        base,
		Log:               testr.New(t),
		SpendIndexTimeout: 50 * time.Millisecond,
	}
	router := newRouterFor(h)

	srv := httptest.NewServer(router)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/v1/projects/alpha?namespace=default")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status=%d, want 200", resp.StatusCode)
	}

	var raw map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		t.Fatalf("decode: %v", err)
	}

	milestones, _ := raw["milestones"].([]any)
	if len(milestones) != 1 {
		t.Fatalf("milestones len=%d, want 1", len(milestones))
	}
	m0, _ := milestones[0].(map[string]any)
	env, ok := m0["envelope"].(map[string]any)
	if !ok {
		t.Fatalf("milestone envelope absent — the Jobs List rode the stalled cache-backed Client instead of JobsReader")
	}
	if got := env["allocatedCents"]; got != float64(5000) {
		t.Errorf("envelope allocatedCents=%v, want 5000", got)
	}
}

// TestSpendIndexTimeoutDefaultsWhenZero pins the zero-value contract: a
// handler with SpendIndexTimeout unset resolves to the package default, so
// production wiring (main.go) needs no explicit value and a zero can never
// mean an already-expired context.
func TestSpendIndexTimeoutDefaultsWhenZero(t *testing.T) {
	h := &ProjectsHandler{}
	if got := h.spendIndexTimeout(); got != defaultSpendIndexTimeout {
		t.Errorf("spendIndexTimeout()=%s, want default %s", got, defaultSpendIndexTimeout)
	}
}

func TestProjectReadModelPreservesUIDsAndRejectsStaleLineage(t *testing.T) {
	p := newProject("alpha", "default", "Running")
	p.UID = "current-project"
	m := newMilestone("m", "default", p.Name, "Running")
	m.UID = "current-milestone"
	ph := newPhase("phase", "default", m.Name, "Running")
	ph.UID = "current-phase"
	pl := newPlan("plan", "default", ph.Name, "Running")
	pl.UID = "current-plan"
	stale := newMilestone("old", "default", p.Name, "Running")
	stale.Labels = map[string]string{"tideproject.k8s/project-uid": "deleted-project"}
	stalePhase := newPhase("old-phase", "default", m.Name, "Running")
	stalePhase.OwnerReferences = []metav1.OwnerReference{{Kind: "Milestone", Name: m.Name, UID: "deleted-milestone"}}
	_, router := newHandler(t, p, m, ph, pl, stale, stalePhase)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/projects/alpha?namespace=default", nil))
	if w.Code != 200 {
		t.Fatalf("GET failed: %s", w.Body.String())
	}
	var got projectDetail
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.UID != string(p.UID) || len(got.Milestones) != 1 || len(got.Phases) != 1 || len(got.Plans) != 1 {
		t.Fatalf("incorrect identity/tree: %+v", got)
	}
	for _, pair := range []struct {
		got         childRef
		uid, parent string
	}{{got.Milestones[0], string(m.UID), string(p.UID)}, {got.Phases[0], string(ph.UID), string(m.UID)}, {got.Plans[0], string(pl.UID), string(ph.UID)}} {
		if pair.got.UID != pair.uid || pair.got.ParentUID != pair.parent {
			t.Errorf("lost UID binding: %+v", pair.got)
		}
	}
	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/projects", nil))
	var list []projectSummary
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].UID != string(p.UID) || list[0].ActiveMilestoneCount != 1 {
		t.Fatalf("stale milestone inflated list: %+v", list)
	}
}
