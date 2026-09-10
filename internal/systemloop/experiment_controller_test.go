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

// Plan 55-04 Task 2 — ExperimentReconciler Pending-phase pipeline envtest
// specs: manifest hard-block, budget gate, evaluator dispatch, and the
// finalizer's reservation release on deletion.
//
// Plan 57-13 Task 3 (appended below) — envtest coverage for the shadow-pair
// dispatch/park/promote/rollback path: sibling derivation and ordering,
// malformed-pair refusal, the non-terminal requeue, park-on-every-outcome,
// and the rung-to-PromotionTarget.Level naming convention.
package systemloop

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	"github.com/jsquirrelz/tide/internal/gates"
	"github.com/jsquirrelz/tide/internal/owner"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
)

var testExperimentSigningKey = []byte("tide-systemloop-test-signing-key")

// newTestExperimentProject builds a minimal, admission-valid Project with
// the given eval-budget cap (0 = unset, matching Project.Spec.Budget's
// omitempty zero value).
func newTestExperimentProject(name string, evalCapCents int64) *tideprojectv1alpha3.Project {
	return &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default"},
		Spec: tideprojectv1alpha3.ProjectSpec{
			SchemaRevision: "v1alpha3",
			TargetRepo:     "https://github.com/example/tide.git",
			Budget:         tideprojectv1alpha3.BudgetConfig{EvalCapCents: evalCapCents},
		},
	}
}

// newTestExperimentDeps builds an ExperimentDeps with a fresh, independent
// ReservationStore per call (tests must never share a store instance) and a
// fixed-response ResolveProvider closure.
func newTestExperimentDeps(verifierImage string, reserveEstimateCents int64) ExperimentDeps {
	return ExperimentDeps{
		EvalReservations:     budget.NewReservationStore(),
		ReserveEstimateCents: reserveEstimateCents,
		VerifierImage:        verifierImage,
		CredproxyImage:       "tide-credproxy:test",
		SigningKey:           testExperimentSigningKey,
		ResolveProvider: func(_ *tideprojectv1alpha3.Project, _ string) pkgdispatch.ProviderSpec {
			return pkgdispatch.ProviderSpec{Vendor: "anthropic", Model: "claude-test"}
		},
	}
}

// reconcileTwice adds the finalizer on the first pass (Reconcile returns
// early immediately after AddFinalizer, mirroring every other
// finalizer-bearing reconciler in this codebase) and runs the real
// Pending-phase pipeline on the second.
func reconcileTwice(r *ExperimentReconciler, key client.ObjectKey) (ctrl.Result, error) {
	if _, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: key}); err != nil {
		return ctrl.Result{}, err
	}
	return r.Reconcile(ctx, ctrl.Request{NamespacedName: key})
}

func newTestExperiment(name, projectRef, candidateRef string) *tideprojectv1alpha3.SystemExperiment {
	return &tideprojectv1alpha3.SystemExperiment{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default"},
		Spec: tideprojectv1alpha3.SystemExperimentSpec{
			ProjectRef:   projectRef,
			CandidateRef: candidateRef,
			Baseline:     tideprojectv1alpha3.BaselineSnapshot{Ref: "v0"},
		},
	}
}

// assertNoEvaluatorJob asserts that the deterministic evaluator Job for exp
// was never created.
func assertNoEvaluatorJob(expUID string) {
	jobName := podjob.VerifierJobName("system", expUID, 1)
	var job batchv1.Job
	err := k8sClient.Get(ctx, client.ObjectKey{Namespace: "default", Name: jobName}, &job)
	Expect(apierrors.IsNotFound(err)).To(BeTrue(), "expected no evaluator Job %q to exist", jobName)
}

var _ = Describe("ExperimentReconciler", func() {
	It("dispatches exactly one evaluator Job and reaches Running with recorded candidate identity", func() {
		project := newTestExperimentProject("proj-exp-clean", 10000)
		Expect(k8sClient.Create(ctx, project)).To(Succeed())

		candidate := newTestCandidate("cand-exp-clean", "default", project.Name)
		candidate.Spec.Identity = tideprojectv1alpha3.CandidateIdentity{
			Model: "claude-sonnet-5", PromptVersion: "v5", RuntimeVersion: "claude-code-2.1.178",
		}
		Expect(k8sClient.Create(ctx, candidate)).To(Succeed())

		exp := newTestExperiment("exp-clean", project.Name, candidate.Name)
		Expect(k8sClient.Create(ctx, exp)).To(Succeed())

		deps := newTestExperimentDeps("tide-verifier:test", 50)
		r := &ExperimentReconciler{Client: k8sClient, Scheme: k8sClient.Scheme(), Deps: deps}
		_, err := reconcileTwice(r, client.ObjectKeyFromObject(exp))
		Expect(err).NotTo(HaveOccurred())

		var got tideprojectv1alpha3.SystemExperiment
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(exp), &got)).To(Succeed())
		Expect(got.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseRunning))
		Expect(got.Status.CandidateVersion).To(Equal(candidate.Spec.Version))
		Expect(got.Status.CandidateIdentity).NotTo(BeNil())
		Expect(got.Status.CandidateIdentity.Model).To(Equal("claude-sonnet-5"))
		// The promotable-surface snapshot the approve arm later promotes
		// from (never a live-candidate re-read) is recorded at dispatch.
		Expect(got.Status.CandidateKind).To(Equal(candidate.Spec.Kind))

		jobName := podjob.VerifierJobName("system", string(got.UID), 1)
		var job batchv1.Job
		Expect(k8sClient.Get(ctx, client.ObjectKey{Namespace: "default", Name: jobName}, &job)).To(Succeed())
		Expect(job.Name).To(Equal(jobName))
		Expect(job.Labels["tideproject.k8s/role"]).To(Equal("verifier"))
		Expect(job.Labels["tideproject.k8s/task-uid"]).To(Equal(string(got.UID)))
		// T-55-21 pool isolation: the estimated-cost label must never be
		// stamped on a system-evaluator Job — the production
		// budget.RederiveReservations pass would absorb it into the
		// production store on manager restart (pool commingle).
		Expect(job.Labels).NotTo(HaveKey("tideproject.k8s/estimated-cost"))

		// envtest runs no garbage collector — an owned Job outlives its
		// parent's deletion and would otherwise count against every later
		// spec's namespace-wide in-flight-1 gate (systemExperimentInFlightCount).
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, &job)).To(Succeed()) })
	})

	It("hard-blocks before dispatch when the candidate's ChangedPaths intersects a protected path", func() {
		project := newTestExperimentProject("proj-exp-blocked", 10000)
		Expect(k8sClient.Create(ctx, project)).To(Succeed())

		candidate := newTestCandidate("cand-exp-blocked", "default", project.Name)
		candidate.Spec.ChangedPaths = []string{"internal/eval/render_test.go"}
		Expect(k8sClient.Create(ctx, candidate)).To(Succeed())

		exp := newTestExperiment("exp-blocked", project.Name, candidate.Name)
		Expect(k8sClient.Create(ctx, exp)).To(Succeed())

		deps := newTestExperimentDeps("tide-verifier:test", 50)
		r := &ExperimentReconciler{Client: k8sClient, Scheme: k8sClient.Scheme(), Deps: deps}
		_, err := reconcileTwice(r, client.ObjectKeyFromObject(exp))
		Expect(err).NotTo(HaveOccurred())

		var got tideprojectv1alpha3.SystemExperiment
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(exp), &got)).To(Succeed())
		Expect(got.Status.Phase).To(Equal(tideprojectv1alpha3.SystemExperimentPhaseManifestBlocked))

		cond := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionFailed)
		Expect(cond).NotTo(BeNil())
		Expect(cond.Reason).To(Equal(tideprojectv1alpha3.ReasonManifestIntersection))
		Expect(cond.Message).To(ContainSubstring("internal/eval/render_test.go"))

		assertNoEvaluatorJob(string(got.UID))
	})

	It("halts with EvalBudgetNotConfigured when EvalCapCents is unset, dispatching no Job", func() {
		project := newTestExperimentProject("proj-exp-nocap", 0)
		Expect(k8sClient.Create(ctx, project)).To(Succeed())

		candidate := newTestCandidate("cand-exp-nocap", "default", project.Name)
		Expect(k8sClient.Create(ctx, candidate)).To(Succeed())

		exp := newTestExperiment("exp-nocap", project.Name, candidate.Name)
		Expect(k8sClient.Create(ctx, exp)).To(Succeed())

		deps := newTestExperimentDeps("tide-verifier:test", 50)
		r := &ExperimentReconciler{Client: k8sClient, Scheme: k8sClient.Scheme(), Deps: deps}
		_, err := reconcileTwice(r, client.ObjectKeyFromObject(exp))
		Expect(err).NotTo(HaveOccurred())

		var got tideprojectv1alpha3.SystemExperiment
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(exp), &got)).To(Succeed())
		Expect(got.Status.Phase).To(BeElementOf("", tideprojectv1alpha3.LevelPhasePending))

		cond := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionEvalBudgetHalt)
		Expect(cond).NotTo(BeNil())
		Expect(cond.Status).To(Equal(metav1.ConditionTrue))
		Expect(cond.Reason).To(Equal(tideprojectv1alpha3.ReasonEvalBudgetNotConfigured))

		assertNoEvaluatorJob(string(got.UID))
	})

	It("halts with EvalBudgetExceeded when headroom is insufficient and STAYS halted after the cap is raised without an explicit resume (55-08 hazard-closure)", func() {
		// This is the exact live incident, now impossible: previously the
		// halted branch requeued every 30s, so raising the cap alone caused
		// the NEXT poll to silently clear the halt and dispatch — a routine
		// poll indistinguishable from an operator resume signal. Sticky halt
		// means raising the cap must NEVER be sufficient on its own.
		project := newTestExperimentProject("proj-exp-exceeded", 1)
		Expect(k8sClient.Create(ctx, project)).To(Succeed())

		candidate := newTestCandidate("cand-exp-exceeded", "default", project.Name)
		Expect(k8sClient.Create(ctx, candidate)).To(Succeed())

		exp := newTestExperiment("exp-exceeded", project.Name, candidate.Name)
		Expect(k8sClient.Create(ctx, exp)).To(Succeed())

		deps := newTestExperimentDeps("tide-verifier:test", 50)
		r := &ExperimentReconciler{Client: k8sClient, Scheme: k8sClient.Scheme(), Deps: deps}
		_, err := reconcileTwice(r, client.ObjectKeyFromObject(exp))
		Expect(err).NotTo(HaveOccurred())

		var got tideprojectv1alpha3.SystemExperiment
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(exp), &got)).To(Succeed())
		cond := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionEvalBudgetHalt)
		Expect(cond).NotTo(BeNil())
		Expect(cond.Status).To(Equal(metav1.ConditionTrue))
		Expect(cond.Reason).To(Equal(tideprojectv1alpha3.ReasonEvalBudgetExceeded))
		Expect(cond.Message).To(ContainSubstring("tide resume proj-exp-exceeded --system exp-exceeded"))
		assertNoEvaluatorJob(string(got.UID))

		// Raise the cap and reconcile repeatedly (simulating the 30s poll
		// window several times over) WITHOUT any resume annotation — the
		// halt must remain True and no Job may ever be created.
		projPatch := client.MergeFrom(project.DeepCopy())
		project.Spec.Budget.EvalCapCents = 10000
		Expect(k8sClient.Patch(ctx, project, projPatch)).To(Succeed())

		for range 3 {
			_, err = r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(exp)})
			Expect(err).NotTo(HaveOccurred())
		}

		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(exp), &got)).To(Succeed())
		Expect(got.Status.Phase).To(BeElementOf("", tideprojectv1alpha3.LevelPhasePending))

		stillHalted := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionEvalBudgetHalt)
		Expect(stillHalted).NotTo(BeNil())
		Expect(stillHalted.Status).To(Equal(metav1.ConditionTrue))
		Expect(stillHalted.Reason).To(Equal(tideprojectv1alpha3.ReasonEvalBudgetExceeded))
		Expect(stillHalted.Message).To(ContainSubstring("tide resume proj-exp-exceeded --system exp-exceeded"))

		assertNoEvaluatorJob(string(got.UID))
	})

	It("clears the halt and dispatches once the operator writes the resume-system annotation and headroom exists", func() {
		project := newTestExperimentProject("proj-exp-resume-ok", 1)
		Expect(k8sClient.Create(ctx, project)).To(Succeed())

		candidate := newTestCandidate("cand-exp-resume-ok", "default", project.Name)
		Expect(k8sClient.Create(ctx, candidate)).To(Succeed())

		exp := newTestExperiment("exp-resume-ok", project.Name, candidate.Name)
		Expect(k8sClient.Create(ctx, exp)).To(Succeed())

		deps := newTestExperimentDeps("tide-verifier:test", 50)
		r := &ExperimentReconciler{Client: k8sClient, Scheme: k8sClient.Scheme(), Deps: deps}
		_, err := reconcileTwice(r, client.ObjectKeyFromObject(exp))
		Expect(err).NotTo(HaveOccurred())

		var got tideprojectv1alpha3.SystemExperiment
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(exp), &got)).To(Succeed())
		Expect(CheckEvalBudgetHalt(&got)).To(BeTrue())

		// Raise the cap AND write the explicit resume annotation.
		projPatch := client.MergeFrom(project.DeepCopy())
		project.Spec.Budget.EvalCapCents = 10000
		Expect(k8sClient.Patch(ctx, project, projPatch)).To(Succeed())

		annoPatch := client.MergeFrom(got.DeepCopy())
		anno := got.GetAnnotations()
		if anno == nil {
			anno = map[string]string{}
		}
		anno[tideprojectv1alpha3.AnnotationSystemResume] = "true"
		got.SetAnnotations(anno)
		Expect(k8sClient.Patch(ctx, &got, annoPatch)).To(Succeed())

		_, err = r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(exp)})
		Expect(err).NotTo(HaveOccurred())

		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(exp), &got)).To(Succeed())
		Expect(got.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseRunning))

		clearedCond := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionEvalBudgetHalt)
		Expect(clearedCond).NotTo(BeNil())
		Expect(clearedCond.Status).To(Equal(metav1.ConditionFalse))

		// One-shot: the resume annotation must be consumed.
		Expect(got.GetAnnotations()).NotTo(HaveKey(tideprojectv1alpha3.AnnotationSystemResume))

		jobName := podjob.VerifierJobName("system", string(got.UID), 1)
		var job batchv1.Job
		Expect(k8sClient.Get(ctx, client.ObjectKey{Namespace: "default", Name: jobName}, &job)).To(Succeed())

		// See the "dispatches exactly one evaluator Job" spec's identical
		// DeferCleanup comment — envtest runs no garbage collector.
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, &job)).To(Succeed()) })
	})

	It("re-halts and still consumes the resume-system annotation one-shot when headroom does not actually exist", func() {
		project := newTestExperimentProject("proj-exp-resume-nohead", 1)
		Expect(k8sClient.Create(ctx, project)).To(Succeed())

		candidate := newTestCandidate("cand-exp-resume-nohead", "default", project.Name)
		Expect(k8sClient.Create(ctx, candidate)).To(Succeed())

		exp := newTestExperiment("exp-resume-nohead", project.Name, candidate.Name)
		Expect(k8sClient.Create(ctx, exp)).To(Succeed())

		deps := newTestExperimentDeps("tide-verifier:test", 50)
		r := &ExperimentReconciler{Client: k8sClient, Scheme: k8sClient.Scheme(), Deps: deps}
		_, err := reconcileTwice(r, client.ObjectKeyFromObject(exp))
		Expect(err).NotTo(HaveOccurred())

		var got tideprojectv1alpha3.SystemExperiment
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(exp), &got)).To(Succeed())
		Expect(CheckEvalBudgetHalt(&got)).To(BeTrue())

		// Write the resume annotation WITHOUT raising the cap — no headroom
		// actually exists.
		annoPatch := client.MergeFrom(got.DeepCopy())
		anno := got.GetAnnotations()
		if anno == nil {
			anno = map[string]string{}
		}
		anno[tideprojectv1alpha3.AnnotationSystemResume] = "true"
		got.SetAnnotations(anno)
		Expect(k8sClient.Patch(ctx, &got, annoPatch)).To(Succeed())

		_, err = r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(exp)})
		Expect(err).NotTo(HaveOccurred())

		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(exp), &got)).To(Succeed())
		Expect(got.Status.Phase).To(BeElementOf("", tideprojectv1alpha3.LevelPhasePending))

		reHalted := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionEvalBudgetHalt)
		Expect(reHalted).NotTo(BeNil())
		Expect(reHalted.Status).To(Equal(metav1.ConditionTrue))

		// One-shot: consumed even though the outcome was a re-halt.
		Expect(got.GetAnnotations()).NotTo(HaveKey(tideprojectv1alpha3.AnnotationSystemResume))

		assertNoEvaluatorJob(string(got.UID))

		// A SECOND reconcile without a fresh resume annotation must stay
		// halted — proves the consume was real, not a fluke of this one pass.
		_, err = r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(exp)})
		Expect(err).NotTo(HaveOccurred())
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(exp), &got)).To(Succeed())
		Expect(CheckEvalBudgetHalt(&got)).To(BeTrue())
		assertNoEvaluatorJob(string(got.UID))
	})

	It("parks benignly in Pending with no Job when no verifier image is configured (LO-01)", func() {
		project := newTestExperimentProject("proj-exp-noimage", 10000)
		Expect(k8sClient.Create(ctx, project)).To(Succeed())

		candidate := newTestCandidate("cand-exp-noimage", "default", project.Name)
		Expect(k8sClient.Create(ctx, candidate)).To(Succeed())

		exp := newTestExperiment("exp-noimage", project.Name, candidate.Name)
		Expect(k8sClient.Create(ctx, exp)).To(Succeed())

		deps := newTestExperimentDeps("", 50)
		r := &ExperimentReconciler{Client: k8sClient, Scheme: k8sClient.Scheme(), Deps: deps}
		_, err := reconcileTwice(r, client.ObjectKeyFromObject(exp))
		Expect(err).NotTo(HaveOccurred())

		var got tideprojectv1alpha3.SystemExperiment
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(exp), &got)).To(Succeed())
		Expect(got.Status.Phase).To(BeElementOf("", tideprojectv1alpha3.LevelPhasePending))

		assertNoEvaluatorJob(string(got.UID))
	})

	It("parks with a ProviderUnresolved condition and no Job when no model resolves for the system tier, then dispatches once one does", func() {
		project := newTestExperimentProject("proj-exp-nomodel", 10000)
		Expect(k8sClient.Create(ctx, project)).To(Succeed())

		candidate := newTestCandidate("cand-exp-nomodel", "default", project.Name)
		Expect(k8sClient.Create(ctx, candidate)).To(Succeed())

		exp := newTestExperiment("exp-nomodel", project.Name, candidate.Name)
		Expect(k8sClient.Create(ctx, exp)).To(Succeed())

		resolvedModel := ""
		deps := newTestExperimentDeps("tide-verifier:test", 50)
		deps.ResolveProvider = func(_ *tideprojectv1alpha3.Project, _ string) pkgdispatch.ProviderSpec {
			return pkgdispatch.ProviderSpec{Vendor: "anthropic", Model: resolvedModel}
		}
		r := &ExperimentReconciler{Client: k8sClient, Scheme: k8sClient.Scheme(), Deps: deps}
		res, err := reconcileTwice(r, client.ObjectKeyFromObject(exp))
		Expect(err).NotTo(HaveOccurred())
		// Self-healing park: requeued, never a permanent stall.
		Expect(res.RequeueAfter).To(BeNumerically(">", 0))

		var got tideprojectv1alpha3.SystemExperiment
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(exp), &got)).To(Succeed())
		Expect(got.Status.Phase).To(BeElementOf("", tideprojectv1alpha3.LevelPhasePending))

		cond := meta.FindStatusCondition(got.Status.Conditions, conditionProviderUnresolved)
		Expect(cond).NotTo(BeNil())
		Expect(cond.Status).To(Equal(metav1.ConditionTrue))
		Expect(cond.Reason).To(Equal(reasonModelUnconfigured))
		Expect(cond.Message).To(ContainSubstring("Levels.Task.Model"))

		assertNoEvaluatorJob(string(got.UID))

		// Operator fixes the config: the next (requeued) reconcile
		// dispatches and clears the park condition.
		resolvedModel = "claude-test"
		_, err = r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(exp)})
		Expect(err).NotTo(HaveOccurred())

		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(exp), &got)).To(Succeed())
		Expect(got.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseRunning))
		cleared := meta.FindStatusCondition(got.Status.Conditions, conditionProviderUnresolved)
		Expect(cleared).NotTo(BeNil())
		Expect(cleared.Status).To(Equal(metav1.ConditionFalse))

		jobName := podjob.VerifierJobName("system", string(got.UID), 1)
		var job batchv1.Job
		Expect(k8sClient.Get(ctx, client.ObjectKey{Namespace: "default", Name: jobName}, &job)).To(Succeed())
		// See the "dispatches exactly one evaluator Job" spec's identical
		// DeferCleanup comment — envtest runs no garbage collector.
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, &job)).To(Succeed()) })
	})

	It("does not self-halt on its own still-held reservation when the Pending pipeline re-runs after a crash before the Running patch", func() {
		// Cap sized so exactly ONE estimate fits: 0 spent + 0 reserved + 50 < 51.
		project := newTestExperimentProject("proj-exp-rerun", 51)
		Expect(k8sClient.Create(ctx, project)).To(Succeed())

		candidate := newTestCandidate("cand-exp-rerun", "default", project.Name)
		Expect(k8sClient.Create(ctx, candidate)).To(Succeed())

		exp := newTestExperiment("exp-rerun", project.Name, candidate.Name)
		Expect(k8sClient.Create(ctx, exp)).To(Succeed())

		deps := newTestExperimentDeps("tide-verifier:test", 50)
		r := &ExperimentReconciler{Client: k8sClient, Scheme: k8sClient.Scheme(), Deps: deps}
		_, err := reconcileTwice(r, client.ObjectKeyFromObject(exp))
		Expect(err).NotTo(HaveOccurred())
		Expect(deps.EvalReservations.TotalReserved()).To(Equal(int64(50)))

		jobName := podjob.VerifierJobName("system", string(exp.UID), 1)
		DeferCleanup(func() {
			_ = k8sClient.Delete(ctx, &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Namespace: "default", Name: jobName}})
		})

		// Simulate the crash window: the Job exists and the reservation is
		// held, but the Running status patch never landed — force the phase
		// back to Pending and re-run the whole pipeline.
		var got tideprojectv1alpha3.SystemExperiment
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(exp), &got)).To(Succeed())
		phasePatch := client.MergeFrom(got.DeepCopy())
		got.Status.Phase = tideprojectv1alpha3.LevelPhasePending
		Expect(k8sClient.Status().Patch(ctx, &got, phasePatch)).To(Succeed())

		_, err = r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(exp)})
		Expect(err).NotTo(HaveOccurred())

		// The re-run must NOT double-count its own held reservation into a
		// sticky halt (own 50 + fresh 50 vs cap 51); it re-dispatches
		// (AlreadyExists treated as success) and returns to Running.
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(exp), &got)).To(Succeed())
		Expect(CheckEvalBudgetHalt(&got)).To(BeFalse())
		Expect(got.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseRunning))
	})

	It("releases its eval reservation when a Running experiment is deleted", func() {
		project := newTestExperimentProject("proj-exp-delete", 10000)
		Expect(k8sClient.Create(ctx, project)).To(Succeed())

		candidate := newTestCandidate("cand-exp-delete", "default", project.Name)
		Expect(k8sClient.Create(ctx, candidate)).To(Succeed())

		exp := newTestExperiment("exp-delete", project.Name, candidate.Name)
		Expect(k8sClient.Create(ctx, exp)).To(Succeed())

		deps := newTestExperimentDeps("tide-verifier:test", 75)
		r := &ExperimentReconciler{Client: k8sClient, Scheme: k8sClient.Scheme(), Deps: deps}
		_, err := reconcileTwice(r, client.ObjectKeyFromObject(exp))
		Expect(err).NotTo(HaveOccurred())
		Expect(deps.EvalReservations.TotalReserved()).To(Equal(int64(75)))

		// envtest runs no garbage collector — the owned evaluator Job
		// outlives exp's own deletion below and would otherwise count
		// against every later spec's namespace-wide in-flight-1 gate.
		jobName := podjob.VerifierJobName("system", string(exp.UID), 1)
		DeferCleanup(func() {
			_ = k8sClient.Delete(ctx, &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Namespace: "default", Name: jobName}})
		})

		Expect(k8sClient.Delete(ctx, exp)).To(Succeed())
		_, err = r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(exp)})
		Expect(err).NotTo(HaveOccurred())

		Expect(deps.EvalReservations.TotalReserved()).To(Equal(int64(0)))
	})
})

// ===========================================================================
// Plan 57-13 Task 3 — envtest coverage for the shadow-pair dispatch, park,
// promote, and rollback path (SYS-02/MIG-04).
// ===========================================================================

// decodeShadowEnvelopeIn extracts and decodes the EnvelopeIn a dispatched
// evaluator Job carries — mirrors internal/controller's own (unexported)
// decodeEnvelopeIn test helper, re-implemented locally since systemloop's
// test package cannot reach it.
func decodeShadowEnvelopeIn(job *batchv1.Job) pkgdispatch.EnvelopeIn {
	var envInB64 string
	for _, c := range job.Spec.Template.Spec.InitContainers {
		if c.Name != podjob.ContainerNameEnvelopeWriter {
			continue
		}
		for _, e := range c.Env {
			if e.Name == "ENVELOPE_IN_B64" {
				envInB64 = e.Value
			}
		}
	}
	ExpectWithOffset(1, envInB64).NotTo(BeEmpty(), "envelope-writer init container must carry ENVELOPE_IN_B64")
	raw, err := base64.StdEncoding.DecodeString(envInB64)
	ExpectWithOffset(1, err).NotTo(HaveOccurred())
	var envIn pkgdispatch.EnvelopeIn
	ExpectWithOffset(1, json.Unmarshal(raw, &envIn)).To(Succeed())
	return envIn
}

// newShadowSiblingTask builds a minimal, admission-valid tidepool sibling
// Task labeled for group at the given numeric index, carrying a
// DispatchOverride.Image (mirrors ExpandTidepool's per-sibling
// materialization shape, Phase 57 D-01) — constructed directly rather than
// through the reporter/ExpandTidepool machinery, since this file exercises
// ExperimentReconciler's own sibling-derivation logic, not tidepool
// expansion itself.
func newShadowSiblingTask(name, group, planRef, rung, image string, index int) *tideprojectv1alpha3.Task {
	return &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: "default",
			Labels: map[string]string{
				owner.LabelTidepoolGroup: group,
				owner.LabelTidepoolRole:  "sibling",
				owner.LabelTidepoolIndex: strconv.Itoa(index),
			},
		},
		Spec: tideprojectv1alpha3.TaskSpec{
			PlanRef:             planRef,
			FilesTouched:        []string{"src/main.go"},
			DeclaredOutputPaths: []string{"artifacts/out.txt"},
			PromptPath:          "envelopes/test/children/" + name + ".json",
			Rung:                rung,
			DispatchOverride:    &tideprojectv1alpha3.DispatchOverride{Image: image},
		},
	}
}

// setShadowSiblingTerminal patches a sibling Task's Status.Phase directly —
// the terminal-phase precondition deriveShadowFloorContext checks before
// dispatching the judge.
func setShadowSiblingTerminal(task *tideprojectv1alpha3.Task, phase string) {
	var got tideprojectv1alpha3.Task
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(task), &got)).To(Succeed())
	patch := client.MergeFrom(got.DeepCopy())
	got.Status.Phase = phase
	Expect(k8sClient.Status().Patch(ctx, &got, patch)).To(Succeed())
}

// newShadowPairTestCandidate builds a "runtime"-kind SystemCandidate whose
// promotion Target names targetLevel/image/imageValue — Kind "runtime"
// requires a Target (CEL rule), matching a rung-promotion candidate's real
// shape.
func newShadowPairTestCandidate(name, projectRef, targetLevel, imageValue string) *tideprojectv1alpha3.SystemCandidate {
	return &tideprojectv1alpha3.SystemCandidate{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default"},
		Spec: tideprojectv1alpha3.SystemCandidateSpec{
			ProjectRef:   projectRef,
			Kind:         "runtime",
			Version:      "v1",
			ChangedPaths: []string{"internal/subagent/anthropic/subagent.go"},
			Target: &tideprojectv1alpha3.PromotionTarget{
				Level: targetLevel, Field: "image", Value: imageValue,
			},
		},
	}
}

// newShadowPairTestExperiment builds a SystemExperiment with ShadowPair set.
func newShadowPairTestExperiment(name, projectRef, candidateRef, group, rung, baselineRef string) *tideprojectv1alpha3.SystemExperiment {
	return &tideprojectv1alpha3.SystemExperiment{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default"},
		Spec: tideprojectv1alpha3.SystemExperimentSpec{
			ProjectRef:   projectRef,
			CandidateRef: candidateRef,
			Baseline:     tideprojectv1alpha3.BaselineSnapshot{Ref: baselineRef},
			ShadowPair:   &tideprojectv1alpha3.ShadowPairRef{TidepoolGroup: group, Rung: rung},
		},
	}
}

// reachShadowPairRunning creates a project, a "runtime"-kind candidate
// (Target.Level=targetLevel, Field=image, Value=candidateImage), two
// terminal (Succeeded) siblings (index 0 = referenceImage, index 1 =
// candidateImage) labeled for group/rung, and a shadow-pair experiment
// naming them — then drives Pending -> dispatch -> Running exactly like
// experiment_completion_test.go's own reachRunning.
func reachShadowPairRunning(deps ExperimentDeps, projectName, group, rung, referenceImage, candidateImage, targetLevel, expName string) (*ExperimentReconciler, *tideprojectv1alpha3.SystemExperiment, string) {
	project := newTestExperimentProject(projectName, 10000)
	Expect(k8sClient.Create(ctx, project)).To(Succeed())

	candidate := newShadowPairTestCandidate(expName+"-cand", project.Name, targetLevel, candidateImage)
	Expect(k8sClient.Create(ctx, candidate)).To(Succeed())

	sib0 := newShadowSiblingTask(expName+"-s0", group, expName+"-plan", rung, referenceImage, 0)
	sib1 := newShadowSiblingTask(expName+"-s1", group, expName+"-plan", rung, candidateImage, 1)
	Expect(k8sClient.Create(ctx, sib0)).To(Succeed())
	Expect(k8sClient.Create(ctx, sib1)).To(Succeed())
	setShadowSiblingTerminal(sib0, tideprojectv1alpha3.LevelPhaseSucceeded)
	setShadowSiblingTerminal(sib1, tideprojectv1alpha3.LevelPhaseSucceeded)

	exp := newShadowPairTestExperiment(expName, project.Name, candidate.Name, group, rung, "cli-baseline-ref")
	Expect(k8sClient.Create(ctx, exp)).To(Succeed())

	r := &ExperimentReconciler{Client: k8sClient, Scheme: k8sClient.Scheme(), Deps: deps}
	_, err := reconcileTwice(r, client.ObjectKeyFromObject(exp))
	Expect(err).NotTo(HaveOccurred())

	var got tideprojectv1alpha3.SystemExperiment
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(exp), &got)).To(Succeed())
	Expect(got.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseRunning))

	jobName := podjob.VerifierJobName("system", string(got.UID), 1)
	return r, &got, jobName
}

var _ = Describe("ExperimentReconciler shadow-pair (Phase 57 SYS-02)", func() {
	It("dispatches a shadow-pair evaluator Job whose envelope renders the floor template, never the comparative one", func() {
		deps := newTestExperimentDeps("tide-verifier:test", 50)
		_, exp, jobName := reachShadowPairRunning(deps, "proj-shadow-dispatch", "shadow-dispatch-group", "plan",
			"ghcr.io/example/tide-cli:v1", "ghcr.io/example/tide-langgraph:v1", "plan", "exp-shadow-dispatch")

		var job batchv1.Job
		Expect(k8sClient.Get(ctx, client.ObjectKey{Namespace: "default", Name: jobName}, &job)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, &job)).To(Succeed()) })

		envIn := decodeShadowEnvelopeIn(&job)
		Expect(envIn.Role).To(Equal("verifier"))
		Expect(envIn.Level).To(Equal("system"))
		// The floor template's own marker text (system_shadow.tmpl).
		Expect(envIn.Prompt).To(ContainSubstring("FLOOR judge"))
		// The comparative template's marker text (system_verifier.tmpl,
		// D-04's explicitly-wrong semantic for a shadow-pair) must be absent.
		Expect(envIn.Prompt).NotTo(ContainSubstring("meets or improves on the baseline"))

		Expect(exp.Status.Evaluation).To(BeNil())
	})

	It("orders siblings by numeric LabelTidepoolIndex, never by name — the candidate slot always lands on index 1", func() {
		project := newTestExperimentProject("proj-shadow-order", 10000)
		Expect(k8sClient.Create(ctx, project)).To(Succeed())

		const cliImage = "ghcr.io/example/tide-cli:v1"
		const lgImage = "ghcr.io/example/tide-langgraph:v1"
		candidate := newShadowPairTestCandidate("cand-shadow-order", project.Name, "plan", lgImage)
		Expect(k8sClient.Create(ctx, candidate)).To(Succeed())

		group := "shadow-order-group"
		// Deliberately named so lexical name order is the OPPOSITE of index
		// order: if ordering ever regressed to a name sort, "aaa-sibling"
		// would land in the reference (index-0) slot instead of the
		// index-marked "zzz-sibling".
		sibIndex0 := newShadowSiblingTask("zzz-sibling", group, "plan-ref", "plan", cliImage, 0)
		sibIndex1 := newShadowSiblingTask("aaa-sibling", group, "plan-ref", "plan", lgImage, 1)
		Expect(k8sClient.Create(ctx, sibIndex0)).To(Succeed())
		Expect(k8sClient.Create(ctx, sibIndex1)).To(Succeed())
		setShadowSiblingTerminal(sibIndex0, tideprojectv1alpha3.LevelPhaseSucceeded)
		setShadowSiblingTerminal(sibIndex1, tideprojectv1alpha3.LevelPhaseSucceeded)

		exp := newShadowPairTestExperiment("exp-shadow-order", project.Name, candidate.Name, group, "plan", "cli-ref")
		Expect(k8sClient.Create(ctx, exp)).To(Succeed())

		deps := newTestExperimentDeps("tide-verifier:test", 50)
		r := &ExperimentReconciler{Client: k8sClient, Scheme: k8sClient.Scheme(), Deps: deps}
		_, err := reconcileTwice(r, client.ObjectKeyFromObject(exp))
		Expect(err).NotTo(HaveOccurred())

		var got tideprojectv1alpha3.SystemExperiment
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(exp), &got)).To(Succeed())
		Expect(got.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseRunning))

		jobName := podjob.VerifierJobName("system", string(got.UID), 1)
		var job batchv1.Job
		Expect(k8sClient.Get(ctx, client.ObjectKey{Namespace: "default", Name: jobName}, &job)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, &job)).To(Succeed()) })

		envIn := decodeShadowEnvelopeIn(&job)
		idxCandidateHeader := strings.Index(envIn.Prompt, "Candidate under review")
		idxReferenceHeader := strings.Index(envIn.Prompt, "Reference (the incumbent")
		idxCandidateImage := strings.Index(envIn.Prompt, "Image: "+lgImage)
		idxReferenceImage := strings.Index(envIn.Prompt, "Image: "+cliImage)

		Expect(idxCandidateHeader).To(BeNumerically(">=", 0))
		Expect(idxReferenceHeader).To(BeNumerically(">", idxCandidateHeader))
		Expect(idxCandidateImage).To(BeNumerically(">", idxCandidateHeader), "index-1 image must render in the CANDIDATE section")
		Expect(idxCandidateImage).To(BeNumerically("<", idxReferenceHeader))
		Expect(idxReferenceImage).To(BeNumerically(">", idxReferenceHeader), "index-0 image must render in the REFERENCE section")
	})

	It("dispatches the shadow evaluator Job with TIDE_SHADOW_CANDIDATE_UID/TIDE_SHADOW_REFERENCE_UID set to the two sibling UIDs (quick task 260729-lge2)", func() {
		project := newTestExperimentProject("proj-shadow-uidenv", 10000)
		Expect(k8sClient.Create(ctx, project)).To(Succeed())

		const cliImage = "ghcr.io/example/tide-cli:v1"
		const lgImage = "ghcr.io/example/tide-langgraph:v1"
		candidate := newShadowPairTestCandidate("cand-shadow-uidenv", project.Name, "plan", lgImage)
		Expect(k8sClient.Create(ctx, candidate)).To(Succeed())

		group := "shadow-uidenv-group"
		// Index 0 = reference/CLI, index 1 = candidate/LangGraph.
		sib0 := newShadowSiblingTask("exp-shadow-uidenv-s0", group, "plan-ref", "plan", cliImage, 0)
		sib1 := newShadowSiblingTask("exp-shadow-uidenv-s1", group, "plan-ref", "plan", lgImage, 1)
		Expect(k8sClient.Create(ctx, sib0)).To(Succeed())
		Expect(k8sClient.Create(ctx, sib1)).To(Succeed())
		setShadowSiblingTerminal(sib0, tideprojectv1alpha3.LevelPhaseSucceeded)
		setShadowSiblingTerminal(sib1, tideprojectv1alpha3.LevelPhaseSucceeded)

		exp := newShadowPairTestExperiment("exp-shadow-uidenv", project.Name, candidate.Name, group, "plan", "cli-ref")
		Expect(k8sClient.Create(ctx, exp)).To(Succeed())

		deps := newTestExperimentDeps("tide-verifier:test", 50)
		r := &ExperimentReconciler{Client: k8sClient, Scheme: k8sClient.Scheme(), Deps: deps}
		_, err := reconcileTwice(r, client.ObjectKeyFromObject(exp))
		Expect(err).NotTo(HaveOccurred())

		var got tideprojectv1alpha3.SystemExperiment
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(exp), &got)).To(Succeed())
		Expect(got.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseRunning))

		jobName := podjob.VerifierJobName("system", string(got.UID), 1)
		var job batchv1.Job
		Expect(k8sClient.Get(ctx, client.ObjectKey{Namespace: "default", Name: jobName}, &job)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, &job)).To(Succeed()) })

		var subagent corev1.Container
		for _, c := range job.Spec.Template.Spec.Containers {
			if c.Name == podjob.ContainerNameSubagent {
				subagent = c
			}
		}
		env := map[string]string{}
		for _, e := range subagent.Env {
			env[e.Name] = e.Value
		}
		Expect(env["TIDE_SHADOW_CANDIDATE_UID"]).To(Equal(string(sib1.UID)))
		Expect(env["TIDE_SHADOW_REFERENCE_UID"]).To(Equal(string(sib0.UID)))
	})

	It("fails the reconcile with a named error and dispatches no Job when the shadow-pair group resolves to the wrong sibling count", func() {
		for _, n := range []int{1, 3} {
			project := newTestExperimentProject(fmt.Sprintf("proj-shadow-malformed-%d", n), 10000)
			Expect(k8sClient.Create(ctx, project)).To(Succeed())

			candidate := newShadowPairTestCandidate(fmt.Sprintf("cand-shadow-malformed-%d", n), project.Name, "plan", "lg-image:v1")
			Expect(k8sClient.Create(ctx, candidate)).To(Succeed())

			group := fmt.Sprintf("shadow-malformed-group-%d", n)
			for i := range n {
				sib := newShadowSiblingTask(fmt.Sprintf("%s-s%d", group, i), group, "plan-ref", "plan", "img:v1", i)
				Expect(k8sClient.Create(ctx, sib)).To(Succeed())
				setShadowSiblingTerminal(sib, tideprojectv1alpha3.LevelPhaseSucceeded)
			}

			exp := newShadowPairTestExperiment(fmt.Sprintf("exp-shadow-malformed-%d", n), project.Name, candidate.Name, group, "plan", "cli-ref")
			Expect(k8sClient.Create(ctx, exp)).To(Succeed())

			deps := newTestExperimentDeps("tide-verifier:test", 50)
			r := &ExperimentReconciler{Client: k8sClient, Scheme: k8sClient.Scheme(), Deps: deps}
			_, err := reconcileTwice(r, client.ObjectKeyFromObject(exp))
			Expect(err).To(HaveOccurred(), "n=%d", n)
			Expect(err.Error()).To(ContainSubstring("want exactly 2"))

			var got tideprojectv1alpha3.SystemExperiment
			Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(exp), &got)).To(Succeed())
			cond := meta.FindStatusCondition(got.Status.Conditions, conditionShadowPairMalformed)
			Expect(cond).NotTo(BeNil())
			Expect(cond.Reason).To(Equal(reasonSiblingCountMismatch))

			assertNoEvaluatorJob(string(got.UID))
		}
	})

	It("requeues without dispatching when a sibling has not reached a terminal phase", func() {
		project := newTestExperimentProject("proj-shadow-nonterm", 10000)
		Expect(k8sClient.Create(ctx, project)).To(Succeed())

		candidate := newShadowPairTestCandidate("cand-shadow-nonterm", project.Name, "plan", "lg-image:v1")
		Expect(k8sClient.Create(ctx, candidate)).To(Succeed())

		group := "shadow-nonterm-group"
		sib0 := newShadowSiblingTask("shadow-nonterm-s0", group, "plan-ref", "plan", "cli-image:v1", 0)
		sib1 := newShadowSiblingTask("shadow-nonterm-s1", group, "plan-ref", "plan", "lg-image:v1", 1)
		Expect(k8sClient.Create(ctx, sib0)).To(Succeed())
		Expect(k8sClient.Create(ctx, sib1)).To(Succeed())
		setShadowSiblingTerminal(sib0, tideprojectv1alpha3.LevelPhaseSucceeded)
		// sib1 deliberately left non-terminal (Status.Phase "").

		exp := newShadowPairTestExperiment("exp-shadow-nonterm", project.Name, candidate.Name, group, "plan", "cli-ref")
		Expect(k8sClient.Create(ctx, exp)).To(Succeed())

		deps := newTestExperimentDeps("tide-verifier:test", 50)
		r := &ExperimentReconciler{Client: k8sClient, Scheme: k8sClient.Scheme(), Deps: deps}
		res, err := reconcileTwice(r, client.ObjectKeyFromObject(exp))
		Expect(err).NotTo(HaveOccurred())
		Expect(res.RequeueAfter).To(BeNumerically(">", 0))

		var got tideprojectv1alpha3.SystemExperiment
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(exp), &got)).To(Succeed())
		Expect(got.Status.Phase).To(BeElementOf("", tideprojectv1alpha3.LevelPhasePending))

		assertNoEvaluatorJob(string(got.UID))
	})

	It("parks at AwaitingApproval with Status.Evaluation populated for BOTH an APPROVED and a BLOCKED shadow-pair floor verdict — no auto-reject", func() {
		for _, tc := range []struct {
			name    string
			verdict pkgdispatch.Verdict
		}{
			{"approved", pkgdispatch.VerdictApproved},
			{"blocked", pkgdispatch.VerdictBlocked},
		} {
			deps := newTestExperimentDeps("tide-verifier:test", 50)
			deps.VerifierOut = stubVerifierOutReader{out: pkgdispatch.EnvelopeOut{
				Verdict: &pkgdispatch.GateDecision{Verdict: tc.verdict, Summary: "floor verdict " + tc.name},
				Usage:   pkgdispatch.Usage{EstimatedCostCents: 7},
			}}

			r, exp, jobName := reachShadowPairRunning(deps, "proj-shadow-park-"+tc.name, "shadow-park-group-"+tc.name, "plan",
				"cli-image:v1", "lg-image:v1", "plan", "exp-shadow-park-"+tc.name)
			markJobTerminal(jobName, true)

			_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(exp)})
			Expect(err).NotTo(HaveOccurred(), tc.name)

			var got tideprojectv1alpha3.SystemExperiment
			Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(exp), &got)).To(Succeed())
			Expect(got.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseAwaitingApproval), tc.name)
			Expect(got.Status.Evaluation).NotTo(BeNil(), tc.name)
			Expect(got.Status.Evaluation.Decision).To(Equal(string(tc.verdict)), tc.name)
			Expect(got.Status.Promotion).To(BeNil(), tc.name+": no promotion without an explicit approval")

			cond := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionWaveOrLevelPaused)
			Expect(cond).NotTo(BeNil(), tc.name)
			Expect(cond.Reason).To(Equal(tideprojectv1alpha3.ReasonAwaitingApproval), tc.name)
		}
	})

	It("promotes the recorded PromotionTarget from an approved shadow-pair experiment, then rolls back to the exact recorded PreviousValue", func() {
		const cliImage = "cli-image:v1"
		const lgImage = "lg-image:v2"
		deps := newTestExperimentDeps("tide-verifier:test", 50)
		deps.VerifierOut = stubVerifierOutReader{out: pkgdispatch.EnvelopeOut{
			Verdict: &pkgdispatch.GateDecision{Verdict: pkgdispatch.VerdictApproved, Summary: "clears the floor"},
			Usage:   pkgdispatch.Usage{EstimatedCostCents: 9},
		}}

		r, exp, jobName := reachShadowPairRunning(deps, "proj-shadow-promote", "shadow-promote-group", "plan",
			cliImage, lgImage, "plan", "exp-shadow-promote")
		markJobTerminal(jobName, true)

		_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(exp)})
		Expect(err).NotTo(HaveOccurred())

		var awaiting tideprojectv1alpha3.SystemExperiment
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(exp), &awaiting)).To(Succeed())
		Expect(awaiting.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseAwaitingApproval))

		annoPatch := client.MergeFrom(awaiting.DeepCopy())
		awaiting.Annotations = map[string]string{gates.AnnotationApprovePrefix + "system": "true"}
		Expect(k8sClient.Patch(ctx, &awaiting, annoPatch)).To(Succeed())

		_, err = r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(exp)})
		Expect(err).NotTo(HaveOccurred())

		var succeeded tideprojectv1alpha3.SystemExperiment
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(exp), &succeeded)).To(Succeed())
		Expect(succeeded.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseSucceeded))
		Expect(succeeded.Status.Promotion).NotTo(BeNil())
		Expect(succeeded.Status.Promotion.Mechanism).To(Equal("levelsPatch"))
		Expect(succeeded.Status.Promotion.Level).To(Equal("plan"))
		Expect(succeeded.Status.Promotion.Field).To(Equal("image"))
		Expect(succeeded.Status.Promotion.Value).To(Equal(lgImage))
		Expect(succeeded.Status.Promotion.PreviousValue).To(BeNil(), "field was unset pre-promotion — nil, not a pointer to empty")

		var gotProject tideprojectv1alpha3.Project
		Expect(k8sClient.Get(ctx, client.ObjectKey{Namespace: "default", Name: "proj-shadow-promote"}, &gotProject)).To(Succeed())
		Expect(gotProject.Spec.Subagent.Levels.Plan).NotTo(BeNil())
		Expect(gotProject.Spec.Subagent.Levels.Plan.Image).To(Equal(lgImage))

		// Rollback: the nil PreviousValue must round-trip back to a
		// collapsed nil tier (isZeroLevelConfig), never an
		// allocated-but-empty LevelConfig.
		rollbackPatch := client.MergeFrom(succeeded.DeepCopy())
		succeeded.Annotations = map[string]string{tideprojectv1alpha3.AnnotationSystemRollback: "true"}
		Expect(k8sClient.Patch(ctx, &succeeded, rollbackPatch)).To(Succeed())

		_, err = r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(exp)})
		Expect(err).NotTo(HaveOccurred())

		var rolledBack tideprojectv1alpha3.SystemExperiment
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(exp), &rolledBack)).To(Succeed())
		Expect(rolledBack.Status.Phase).To(Equal(tideprojectv1alpha3.SystemExperimentPhaseRolledBack))
		Expect(rolledBack.Status.RolledBackAt).NotTo(BeNil())

		var postProject tideprojectv1alpha3.Project
		Expect(k8sClient.Get(ctx, client.ObjectKey{Namespace: "default", Name: "proj-shadow-promote"}, &postProject)).To(Succeed())
		Expect(postProject.Spec.Subagent.Levels.Plan).To(BeNil(), "rollback must collapse an all-zero LevelConfig back to nil")
	})

	It(`promotes a Rung: "project" shadow pair through PromotionTarget{Level: "milestone"} — the executable record of the naming convention`, func() {
		const cliImage = "cli-image:v1"
		const lgImage = "lg-image:project-rung"

		project := newTestExperimentProject("proj-shadow-rung", 10000)
		Expect(k8sClient.Create(ctx, project)).To(Succeed())

		// levelOverrideKey("project") == "milestone" (dispatch_helpers.go's
		// NAMING TRAP doc comment): the DISPATCH level is "project", the
		// CONFIG key a project-rung promotion writes is Levels.Milestone.
		// The fixture sets Target.Level="milestone" explicitly — the
		// controller never derives it from Rung — proving the mapping
		// end to end.
		candidate := newShadowPairTestCandidate("cand-shadow-rung", project.Name, "milestone", lgImage)
		Expect(k8sClient.Create(ctx, candidate)).To(Succeed())

		group := "shadow-rung-group"
		sib0 := newShadowSiblingTask("shadow-rung-s0", group, "plan-ref", "project", cliImage, 0)
		sib1 := newShadowSiblingTask("shadow-rung-s1", group, "plan-ref", "project", lgImage, 1)
		Expect(k8sClient.Create(ctx, sib0)).To(Succeed())
		Expect(k8sClient.Create(ctx, sib1)).To(Succeed())
		setShadowSiblingTerminal(sib0, tideprojectv1alpha3.LevelPhaseSucceeded)
		setShadowSiblingTerminal(sib1, tideprojectv1alpha3.LevelPhaseSucceeded)

		exp := &tideprojectv1alpha3.SystemExperiment{
			ObjectMeta: metav1.ObjectMeta{Name: "exp-shadow-rung", Namespace: "default"},
			Spec: tideprojectv1alpha3.SystemExperimentSpec{
				ProjectRef:   project.Name,
				CandidateRef: candidate.Name,
				Baseline:     tideprojectv1alpha3.BaselineSnapshot{Ref: "cli-ref"},
				ShadowPair:   &tideprojectv1alpha3.ShadowPairRef{TidepoolGroup: group, Rung: "project"},
			},
		}
		Expect(k8sClient.Create(ctx, exp)).To(Succeed())

		deps := newTestExperimentDeps("tide-verifier:test", 50)
		deps.VerifierOut = stubVerifierOutReader{out: pkgdispatch.EnvelopeOut{
			Verdict: &pkgdispatch.GateDecision{Verdict: pkgdispatch.VerdictApproved, Summary: "clears the floor"},
			Usage:   pkgdispatch.Usage{EstimatedCostCents: 3},
		}}
		r := &ExperimentReconciler{Client: k8sClient, Scheme: k8sClient.Scheme(), Deps: deps}
		_, err := reconcileTwice(r, client.ObjectKeyFromObject(exp))
		Expect(err).NotTo(HaveOccurred())

		var running tideprojectv1alpha3.SystemExperiment
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(exp), &running)).To(Succeed())
		Expect(running.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseRunning))

		jobName := podjob.VerifierJobName("system", string(running.UID), 1)
		markJobTerminal(jobName, true)

		_, err = r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(exp)})
		Expect(err).NotTo(HaveOccurred())

		var awaiting tideprojectv1alpha3.SystemExperiment
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(exp), &awaiting)).To(Succeed())
		Expect(awaiting.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseAwaitingApproval))

		annoPatch := client.MergeFrom(awaiting.DeepCopy())
		awaiting.Annotations = map[string]string{gates.AnnotationApprovePrefix + "system": "true"}
		Expect(k8sClient.Patch(ctx, &awaiting, annoPatch)).To(Succeed())

		_, err = r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(exp)})
		Expect(err).NotTo(HaveOccurred())

		var succeeded tideprojectv1alpha3.SystemExperiment
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(exp), &succeeded)).To(Succeed())
		Expect(succeeded.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseSucceeded))
		Expect(succeeded.Status.Promotion).NotTo(BeNil())
		Expect(succeeded.Status.Promotion.Level).To(Equal("milestone"))
		Expect(succeeded.Status.Promotion.Value).To(Equal(lgImage))

		var gotProject tideprojectv1alpha3.Project
		Expect(k8sClient.Get(ctx, client.ObjectKey{Namespace: "default", Name: "proj-shadow-rung"}, &gotProject)).To(Succeed())
		Expect(gotProject.Spec.Subagent.Levels.Milestone).NotTo(BeNil())
		Expect(gotProject.Spec.Subagent.Levels.Milestone.Image).To(Equal(lgImage))
	})
})

// Phase 60 MIG-05 plan 05 Task 1: the task rung's dispatch-time
// template-selection arm — a Rung: "task" shadow pair renders the executor
// floor (never the planner floor), and the four planner rungs are
// unaffected (regression coverage for the new floorCtx.Rung == "task"
// branch inside dispatch's existing floorCtx != nil arm).
var _ = Describe("ExperimentReconciler shadow-pair task rung (Phase 60 MIG-05)", func() {
	It("renders the executor floor template (not the planner floor) for a Rung: task shadow pair, threading the fixture gate command and sibling UIDs via env vars only", func() {
		project := newTestExperimentProject("proj-shadow-task-rung", 10000)
		Expect(k8sClient.Create(ctx, project)).To(Succeed())

		const cliImage = "ghcr.io/example/tide-cli:v1"
		const lgImage = "ghcr.io/example/tide-langgraph:v1"
		const fixtureGateCommand = "go test ./..."
		candidate := newShadowPairTestCandidate("cand-shadow-task-rung", project.Name, "task", lgImage)
		Expect(k8sClient.Create(ctx, candidate)).To(Succeed())

		group := "shadow-task-rung-group"
		// Both siblings run the SAME fixture (D-18) — the gate command is
		// set on both, mirroring what ExpandTidepool actually materializes.
		sib0 := newShadowSiblingTask("exp-shadow-task-rung-s0", group, "plan-ref", "task", cliImage, 0)
		sib0.Spec.Verification.GateCommand = fixtureGateCommand
		sib1 := newShadowSiblingTask("exp-shadow-task-rung-s1", group, "plan-ref", "task", lgImage, 1)
		sib1.Spec.Verification.GateCommand = fixtureGateCommand
		Expect(k8sClient.Create(ctx, sib0)).To(Succeed())
		Expect(k8sClient.Create(ctx, sib1)).To(Succeed())
		setShadowSiblingTerminal(sib0, tideprojectv1alpha3.LevelPhaseSucceeded)
		setShadowSiblingTerminal(sib1, tideprojectv1alpha3.LevelPhaseSucceeded)

		exp := newShadowPairTestExperiment("exp-shadow-task-rung", project.Name, candidate.Name, group, "task", "cli-ref")
		Expect(k8sClient.Create(ctx, exp)).To(Succeed())

		deps := newTestExperimentDeps("tide-verifier:test", 50)
		r := &ExperimentReconciler{Client: k8sClient, Scheme: k8sClient.Scheme(), Deps: deps}
		_, err := reconcileTwice(r, client.ObjectKeyFromObject(exp))
		Expect(err).NotTo(HaveOccurred())

		var got tideprojectv1alpha3.SystemExperiment
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(exp), &got)).To(Succeed())
		Expect(got.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseRunning))

		jobName := podjob.VerifierJobName("system", string(got.UID), 1)
		var job batchv1.Job
		Expect(k8sClient.Get(ctx, client.ObjectKey{Namespace: "default", Name: jobName}, &job)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, &job)).To(Succeed()) })

		envIn := decodeShadowEnvelopeIn(&job)
		Expect(envIn.Role).To(Equal("verifier"))
		Expect(envIn.Level).To(Equal("system"))
		// The executor floor's own marker text (system_shadow_executor.tmpl) —
		// note {{.Rung}} renders "task" here, giving the literal phrase below.
		Expect(envIn.Prompt).To(ContainSubstring("FLOOR judge for the task executor rung"))
		Expect(envIn.Prompt).To(ContainSubstring("Tool-loop behavior"))
		// The planner floor's own marker text must be absent — proves the
		// dispatch did NOT fall through to RenderShadowFloorPrompt.
		Expect(envIn.Prompt).NotTo(ContainSubstring("Schema validity"))
		Expect(envIn.Prompt).NotTo(ContainSubstring("Decomposition faithfulness"))

		// The evidence placeholder tokens must appear literally — proof the
		// controller reached ExecutorShadowFloorContext's construction and
		// left the real content substitution to the pod-side
		// executor_evidence.py (Task 2), never resolving it here.
		Expect(envIn.Prompt).To(ContainSubstring("__CANDIDATE_DIFF__"))
		Expect(envIn.Prompt).To(ContainSubstring("__CANDIDATE_GATE_RESULT__"))
		Expect(envIn.Prompt).To(ContainSubstring("__CANDIDATE_RUN_EVIDENCE__"))
		Expect(envIn.Prompt).To(ContainSubstring("__CANDIDATE_TOOL_LOOP_TRACE__"))
		Expect(envIn.Prompt).To(ContainSubstring("__REFERENCE_DIFF__"))
		Expect(envIn.Prompt).To(ContainSubstring("__REFERENCE_GATE_RESULT__"))
		Expect(envIn.Prompt).To(ContainSubstring("__REFERENCE_RUN_EVIDENCE__"))
		Expect(envIn.Prompt).To(ContainSubstring("__REFERENCE_TOOL_LOOP_TRACE__"))

		// The raw fixture gate command is never template-rendered —
		// ExecutorShadowFloorContext carries no raw-command field.
		Expect(envIn.Prompt).NotTo(ContainSubstring(fixtureGateCommand))

		var subagent corev1.Container
		for _, c := range job.Spec.Template.Spec.Containers {
			if c.Name == podjob.ContainerNameSubagent {
				subagent = c
			}
		}
		env := map[string]string{}
		for _, e := range subagent.Env {
			env[e.Name] = e.Value
		}
		Expect(env["TIDE_SHADOW_CANDIDATE_UID"]).To(Equal(string(sib1.UID)))
		Expect(env["TIDE_SHADOW_REFERENCE_UID"]).To(Equal(string(sib0.UID)))
		Expect(env["TIDE_GATE_COMMAND"]).To(Equal(fixtureGateCommand))
	})

	It("still renders the planner floor (never the executor floor) for the four planner rungs — no regression from the task-rung template-selection arm", func() {
		deps := newTestExperimentDeps("tide-verifier:test", 50)
		_, exp, jobName := reachShadowPairRunning(deps, "proj-shadow-planner-noregress", "shadow-planner-noregress-group", "plan",
			"ghcr.io/example/tide-cli:v1", "ghcr.io/example/tide-langgraph:v1", "plan", "exp-shadow-planner-noregress")

		var job batchv1.Job
		Expect(k8sClient.Get(ctx, client.ObjectKey{Namespace: "default", Name: jobName}, &job)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, &job)).To(Succeed()) })

		envIn := decodeShadowEnvelopeIn(&job)
		Expect(envIn.Prompt).NotTo(ContainSubstring("executor rung"))
		Expect(envIn.Prompt).NotTo(ContainSubstring("Tool-loop behavior"))
		Expect(envIn.Prompt).To(ContainSubstring("Schema validity"))

		Expect(exp.Status.Evaluation).To(BeNil())

		// A planner-rung dispatch (Rung != "task") must never carry
		// TIDE_GATE_COMMAND — that env var is gated on floorCtx.Rung ==
		// "task" only.
		var subagent corev1.Container
		for _, c := range job.Spec.Template.Spec.Containers {
			if c.Name == podjob.ContainerNameSubagent {
				subagent = c
			}
		}
		for _, e := range subagent.Env {
			Expect(e.Name).NotTo(Equal("TIDE_GATE_COMMAND"), "planner-rung dispatch must never carry TIDE_GATE_COMMAND")
		}
	})
})
