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
package systemloop

import (
	batchv1 "k8s.io/api/batch/v1"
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
