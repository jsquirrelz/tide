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

// Phase 62 Plan 05 Task 3: tests for internal/systemloop's first span
// emission. Two styles, mirroring internal/controller's own split:
//
//   - Plain testing.T functions for the two emitters in isolation, using a
//     fake client (sigs.k8s.io/controller-runtime/pkg/client/fake) so no
//     envtest is needed to prove attribute shape, nil-project skip, and the
//     verb/node composition — `go test ./internal/systemloop/... -run
//     'SynthesizeExperimentEvaluationSpan|SynthesizePromotionSpan'
//     -count=1`.
//   - One Ginkgo spec (registered into the package's existing suite via
//     suite_test.go's TestSystemloop) reusing experiment_completion_test.go's
//     reachRunning/markJobTerminal envtest helpers, proving the ONE
//     real-world behavior the isolated unit tests structurally cannot: a
//     second reconcile of an already-terminal experiment emits nothing.
package systemloop

import (
	"context"
	"errors"
	"testing"

	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	tracenoop "go.opentelemetry.io/otel/trace/noop"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
)

const promotionSpanTestProjectUID = "22222222-2222-2222-2222-222222222222"

// promotionSpanTestScheme builds a fresh runtime.Scheme with
// tideprojectv1alpha3 registered — a local scheme rather than the global
// k8s.io/client-go/kubernetes/scheme.Scheme, since these plain testing.T
// functions may run independently of suite_test.go's BeforeSuite (which
// registers tideprojectv1alpha3 onto the global scheme only for the Ginkgo
// spec below).
func promotionSpanTestScheme(t *testing.T) *runtime.Scheme {
	t.Helper()
	s := runtime.NewScheme()
	if err := tideprojectv1alpha3.AddToScheme(s); err != nil {
		t.Fatalf("AddToScheme: %v", err)
	}
	return s
}

// setupPromotionSpanExporter swaps the global TracerProvider for an
// in-memory one, restoring the previous provider on t.Cleanup — mirrors
// internal/controller/span_emission_unit_test.go's setupSpanExporter
// exactly (duplicated, not shared: this package cannot import
// internal/controller, RESEARCH.md Pitfall 2).
func setupPromotionSpanExporter(t *testing.T) *tracetest.InMemoryExporter {
	t.Helper()
	exp := tracetest.NewInMemoryExporter()
	prev := otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSyncer(exp)))
	t.Cleanup(func() { otel.SetTracerProvider(prev) })
	return exp
}

// fakeExperimentClient builds a fake client seeded with a single Project
// fixture — enough for resolveExperimentProject's Get, with none of
// envtest's real-apiserver overhead.
func fakeExperimentClient(t *testing.T, project *tideprojectv1alpha3.Project) client.Client {
	t.Helper()
	return fake.NewClientBuilder().WithScheme(promotionSpanTestScheme(t)).WithObjects(project).Build()
}

func promotionSpanTestExperiment(name, projectRef string) *tideprojectv1alpha3.SystemExperiment {
	return &tideprojectv1alpha3.SystemExperiment{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default"},
		Spec:       tideprojectv1alpha3.SystemExperimentSpec{ProjectRef: projectRef},
	}
}

// ─── WR-05: patch-then-emit, never emit-then-patch ─────────────────────────

// TestPatchRunningTerminalEmitsOnlyAfterSuccessfulPatch is WR-05's regression
// lock. synthesizeExperimentEvaluationSpan used to fire immediately BEFORE
// r.Status().Patch. The once-only argument — "gated on reconcileRunning's
// pre-patch exp.Status.Evaluation == nil" — only holds when the patch
// actually lands: on a Conflict or transient patch error the reconcile
// retries, re-enters patchRunningTerminal, and emits a SECOND
// system.evaluation span. That inverts the codebase's own mark-then-emit
// discipline (emitBudgetResumeSpanIfNeeded, PhaseSpanEmittedUID,
// recordPromotion), which deliberately chooses span loss over duplication.
func TestPatchRunningTerminalEmitsOnlyAfterSuccessfulPatch(t *testing.T) {
	spanExp := setupPromotionSpanExporter(t)

	project := &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{
			Name: "proj-wr05", Namespace: "default", UID: types.UID(promotionSpanTestProjectUID),
		},
	}
	experiment := promotionSpanTestExperiment("exp-wr05", project.Name)
	experiment.Status.Phase = tideprojectv1alpha3.LevelPhaseRunning

	failPatch := true
	c := fake.NewClientBuilder().
		WithScheme(promotionSpanTestScheme(t)).
		WithObjects(project, experiment).
		WithStatusSubresource(&tideprojectv1alpha3.SystemExperiment{}).
		WithInterceptorFuncs(interceptor.Funcs{
			SubResourcePatch: func(ctx context.Context, cl client.Client, subResource string, obj client.Object, patch client.Patch, opts ...client.SubResourcePatchOption) error {
				if _, isExp := obj.(*tideprojectv1alpha3.SystemExperiment); isExp && failPatch {
					return apierrors.NewConflict(
						schema.GroupResource{Group: "tideproject.k8s", Resource: "systemexperiments"},
						obj.GetName(), errors.New("simulated transient conflict"))
				}
				return cl.Status().Patch(ctx, obj, patch, opts...)
			},
		}).
		Build()

	r := &ExperimentReconciler{Client: c, Scheme: promotionSpanTestScheme(t)}
	out := pkgdispatch.EnvelopeOut{
		Verdict: &pkgdispatch.GateDecision{Verdict: pkgdispatch.VerdictApproved},
	}

	if _, err := r.patchRunningTerminal(context.Background(), experiment.DeepCopy(), out); err == nil {
		t.Fatal("expected the injected status-patch conflict to surface as an error")
	}
	if got := len(spanExp.GetSpans()); got != 0 {
		t.Fatalf("recorded %d spans after a FAILED status patch; want 0 — the retry would duplicate it", got)
	}

	// The conflict clears; the retried reconcile emits exactly one span.
	failPatch = false
	if _, err := r.patchRunningTerminal(context.Background(), experiment.DeepCopy(), out); err != nil {
		t.Fatalf("retry patchRunningTerminal: %v", err)
	}
	if got := len(spanExp.GetSpans()); got != 1 {
		t.Errorf("recorded %d spans across the failed + retried pass; want exactly 1", got)
	}
}

// ─── synthesizeExperimentEvaluationSpan ────────────────────────────────────

func TestSynthesizeExperimentEvaluationSpanNoProjectSkipsEmission(t *testing.T) {
	exp := setupPromotionSpanExporter(t)
	c := fake.NewClientBuilder().WithScheme(promotionSpanTestScheme(t)).Build()
	systemExp := promotionSpanTestExperiment("exp-1", "does-not-exist")

	got := synthesizeExperimentEvaluationSpan(context.Background(), c, systemExp, pkgdispatch.EnvelopeOut{}, pkgdispatch.VerdictApproved, true)
	if got {
		t.Errorf("synthesizeExperimentEvaluationSpan(no Project) = true, want false")
	}
	if len(exp.GetSpans()) != 0 {
		t.Errorf("recorded %d spans, want 0", len(exp.GetSpans()))
	}
}

func TestSynthesizeExperimentEvaluationSpanEmitsEvaluationResult(t *testing.T) {
	spanExp := setupPromotionSpanExporter(t)
	project := &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: "proj-1", Namespace: "default", UID: types.UID(promotionSpanTestProjectUID)},
	}
	c := fakeExperimentClient(t, project)
	systemExp := promotionSpanTestExperiment("exp-1", "proj-1")
	out := pkgdispatch.EnvelopeOut{
		AttemptID: "exp-1-attempt", LoopRunID: "exp-1-run",
		Usage: pkgdispatch.Usage{Iterations: 1},
	}

	got := synthesizeExperimentEvaluationSpan(context.Background(), c, systemExp, out, pkgdispatch.VerdictApproved, true)
	if !got {
		t.Fatalf("synthesizeExperimentEvaluationSpan(happy path) = false, want true")
	}

	spans := spanExp.GetSpans()
	if len(spans) != 1 {
		t.Fatalf("recorded %d spans, want exactly 1", len(spans))
	}
	span := spans[0]

	wantAttrs := map[string]string{
		"evaluation.result": "APPROVED",
		"session.id":        promotionSpanTestProjectUID,
		"loop.kind":         "evaluator",
	}
	for _, kv := range span.Attributes {
		if want, ok := wantAttrs[string(kv.Key)]; ok {
			if kv.Value.AsString() != want {
				t.Errorf("attribute %q = %q, want %q", kv.Key, kv.Value.AsString(), want)
			}
			delete(wantAttrs, string(kv.Key))
		}
	}
	for missing := range wantAttrs {
		t.Errorf("span missing attribute %q", missing)
	}

	foundHumanIntervention := false
	for _, kv := range span.Attributes {
		if string(kv.Key) == "human_intervention" && kv.Value.AsBool() {
			foundHumanIntervention = true
		}
	}
	if !foundHumanIntervention {
		t.Errorf("span missing human_intervention=true (parkedForApproval=true)")
	}
}

func TestSynthesizeExperimentEvaluationSpanNoHumanInterventionWhenNotParked(t *testing.T) {
	spanExp := setupPromotionSpanExporter(t)
	project := &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: "proj-1", Namespace: "default", UID: types.UID(promotionSpanTestProjectUID)},
	}
	c := fakeExperimentClient(t, project)
	systemExp := promotionSpanTestExperiment("exp-1", "proj-1")

	got := synthesizeExperimentEvaluationSpan(context.Background(), c, systemExp, pkgdispatch.EnvelopeOut{}, pkgdispatch.VerdictRepairable, false)
	if !got {
		t.Fatalf("synthesizeExperimentEvaluationSpan(rejected, not parked) = false, want true")
	}

	spans := spanExp.GetSpans()
	if len(spans) != 1 {
		t.Fatalf("recorded %d spans, want exactly 1", len(spans))
	}
	for _, kv := range spans[0].Attributes {
		if string(kv.Key) == "human_intervention" {
			t.Errorf("span unexpectedly carries human_intervention (parkedForApproval=false)")
		}
	}
}

func TestSynthesizeExperimentEvaluationSpanTracingDarkReturnsFalse(t *testing.T) {
	prev := otel.GetTracerProvider()
	otel.SetTracerProvider(tracenoop.NewTracerProvider())
	t.Cleanup(func() { otel.SetTracerProvider(prev) })

	project := &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: "proj-1", Namespace: "default", UID: types.UID(promotionSpanTestProjectUID)},
	}
	c := fakeExperimentClient(t, project)
	systemExp := promotionSpanTestExperiment("exp-1", "proj-1")

	got := synthesizeExperimentEvaluationSpan(context.Background(), c, systemExp, pkgdispatch.EnvelopeOut{}, pkgdispatch.VerdictApproved, true)
	if got {
		t.Errorf("synthesizeExperimentEvaluationSpan(tracing dark) = true, want false")
	}
}

// ─── synthesizePromotionSpan ────────────────────────────────────────────────

func TestSynthesizePromotionSpanLevelsPatchNamesTarget(t *testing.T) {
	spanExp := setupPromotionSpanExporter(t)
	project := &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: "proj-1", Namespace: "default", UID: types.UID(promotionSpanTestProjectUID)},
	}
	c := fakeExperimentClient(t, project)
	systemExp := promotionSpanTestExperiment("exp-1", "proj-1")
	record := &tideprojectv1alpha3.PromotionRecord{Mechanism: promotionMechanismLevelsPatch, Level: "milestone", Field: "model"}

	got := synthesizePromotionSpan(context.Background(), c, systemExp, "promote", record)
	if !got {
		t.Fatalf("synthesizePromotionSpan(levelsPatch) = false, want true")
	}

	spans := spanExp.GetSpans()
	if len(spans) != 1 {
		t.Fatalf("recorded %d spans, want exactly 1", len(spans))
	}
	span := spans[0]

	wantAttrs := map[string]string{
		"tide.oversight.node": "milestone/model",
		"tide.oversight.verb": "promote",
		"session.id":          promotionSpanTestProjectUID,
	}
	for _, kv := range span.Attributes {
		if want, ok := wantAttrs[string(kv.Key)]; ok {
			if kv.Value.AsString() != want {
				t.Errorf("attribute %q = %q, want %q", kv.Key, kv.Value.AsString(), want)
			}
			delete(wantAttrs, string(kv.Key))
		}
	}
	for missing := range wantAttrs {
		t.Errorf("span missing attribute %q", missing)
	}
}

func TestSynthesizePromotionSpanGitMechanismNamesTemplatePrompt(t *testing.T) {
	spanExp := setupPromotionSpanExporter(t)
	project := &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: "proj-1", Namespace: "default", UID: types.UID(promotionSpanTestProjectUID)},
	}
	c := fakeExperimentClient(t, project)
	systemExp := promotionSpanTestExperiment("exp-1", "proj-1")
	record := &tideprojectv1alpha3.PromotionRecord{Mechanism: promotionMechanismGit}

	got := synthesizePromotionSpan(context.Background(), c, systemExp, "promote", record)
	if !got {
		t.Fatalf("synthesizePromotionSpan(git mechanism) = false, want true")
	}

	spans := spanExp.GetSpans()
	if len(spans) != 1 {
		t.Fatalf("recorded %d spans, want exactly 1", len(spans))
	}
	for _, kv := range spans[0].Attributes {
		if string(kv.Key) == "tide.oversight.node" && kv.Value.AsString() != "template/prompt" {
			t.Errorf("tide.oversight.node = %q, want %q", kv.Value.AsString(), "template/prompt")
		}
	}
}

func TestSynthesizePromotionSpanRollbackVerb(t *testing.T) {
	spanExp := setupPromotionSpanExporter(t)
	project := &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: "proj-1", Namespace: "default", UID: types.UID(promotionSpanTestProjectUID)},
	}
	c := fakeExperimentClient(t, project)
	systemExp := promotionSpanTestExperiment("exp-1", "proj-1")
	record := &tideprojectv1alpha3.PromotionRecord{Mechanism: promotionMechanismLevelsPatch, Level: "phase", Field: "vendor"}

	got := synthesizePromotionSpan(context.Background(), c, systemExp, "rollback", record)
	if !got {
		t.Fatalf("synthesizePromotionSpan(rollback) = false, want true")
	}

	spans := spanExp.GetSpans()
	if len(spans) != 1 {
		t.Fatalf("recorded %d spans, want exactly 1", len(spans))
	}
	foundHumanIntervention := false
	for _, kv := range spans[0].Attributes {
		if string(kv.Key) == "tide.oversight.verb" && kv.Value.AsString() != "rollback" {
			t.Errorf("tide.oversight.verb = %q, want %q", kv.Value.AsString(), "rollback")
		}
		if string(kv.Key) == "human_intervention" && kv.Value.AsBool() {
			foundHumanIntervention = true
		}
	}
	if !foundHumanIntervention {
		t.Errorf("rollback span missing human_intervention=true (every promotion/rollback is human-directed)")
	}
}

func TestSynthesizePromotionSpanNoProjectSkipsEmission(t *testing.T) {
	exp := setupPromotionSpanExporter(t)
	c := fake.NewClientBuilder().WithScheme(promotionSpanTestScheme(t)).Build()
	systemExp := promotionSpanTestExperiment("exp-1", "does-not-exist")
	record := &tideprojectv1alpha3.PromotionRecord{Mechanism: promotionMechanismLevelsPatch, Level: "task", Field: "image"}

	got := synthesizePromotionSpan(context.Background(), c, systemExp, "promote", record)
	if got {
		t.Errorf("synthesizePromotionSpan(no Project) = true, want false")
	}
	if len(exp.GetSpans()) != 0 {
		t.Errorf("recorded %d spans, want 0", len(exp.GetSpans()))
	}
}

// ─── second-terminalization-emits-nothing (Ginkgo, envtest) ───────────────

var _ = Describe("System-loop span emission", func() {
	It("emits exactly one evaluation span on first terminalization and none on a second reconcile of the same terminal experiment", func() {
		spanExp := tracetest.NewInMemoryExporter()
		prevProvider := otel.GetTracerProvider()
		otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSyncer(spanExp)))
		DeferCleanup(func() { otel.SetTracerProvider(prevProvider) })

		deps := newTestExperimentDeps("tide-verifier:test", 50)
		deps.VerifierOut = stubVerifierOutReader{out: pkgdispatch.EnvelopeOut{
			Verdict: &pkgdispatch.GateDecision{Verdict: pkgdispatch.VerdictApproved, Summary: "matches baseline"},
			Usage:   pkgdispatch.Usage{EstimatedCostCents: 7},
		}}

		r, exp, jobName := reachRunning(deps, "proj-span-second-lap", "cand-span-second-lap", "exp-span-second-lap")
		markJobTerminal(jobName, true)

		_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(exp)})
		Expect(err).NotTo(HaveOccurred())
		Expect(spanExp.GetSpans()).To(HaveLen(1), "first terminalization must emit exactly one evaluation span")

		// Second reconcile of the same now-terminal experiment: reconcileRunning's
		// own exp.Status.Evaluation != nil guard must short-circuit BEFORE
		// patchRunningTerminal (and therefore before the span emitter) is ever
		// reached again — no second span, no double-count.
		_, err = r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(exp)})
		Expect(err).NotTo(HaveOccurred())
		Expect(spanExp.GetSpans()).To(HaveLen(1), "a second reconcile of an already-terminal experiment must emit nothing")
	})
})
