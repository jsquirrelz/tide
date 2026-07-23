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

// Plan 55-05 Task 2 — envtest specs for the Running-phase completion paths
// (experiment_completion.go), driven through an injected stub
// VerifierOutReader. Reuses the 55-04 fixtures (newTestExperimentProject,
// newTestCandidate, newTestExperiment, newTestExperimentDeps,
// reconcileTwice) from experiment_controller_test.go/candidate_controller_test.go
// to reach Running, then marks the dispatched evaluator Job terminal exactly
// as task_controller_test.go's own Job-completion specs do.
package systemloop

import (
	"context"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
)

// stubVerifierOutReader is a test-local, fully-controlled VerifierOutReader —
// no real pod/PVC read path is exercised, exactly the injected-reader shape
// ExperimentDeps.VerifierOut was declared for in 55-04.
type stubVerifierOutReader struct {
	out pkgdispatch.EnvelopeOut
	err error
}

func (s stubVerifierOutReader) ReadVerifierOut(_ context.Context, _, _ string) (pkgdispatch.EnvelopeOut, error) {
	return s.out, s.err
}

// reachRunning drives a fresh project/candidate/experiment through
// reconcileTwice (Pending -> dispatch -> Running, exactly like
// experiment_controller_test.go's own dispatch specs), then hands back the
// experiment and its dispatched evaluator Job's name for the caller to mark
// terminal.
func reachRunning(deps ExperimentDeps, projectName, candidateName, expName string) (*ExperimentReconciler, *tideprojectv1alpha3.SystemExperiment, string) {
	project := newTestExperimentProject(projectName, 10000)
	Expect(k8sClient.Create(ctx, project)).To(Succeed())

	candidate := newTestCandidate(candidateName, "default", project.Name)
	Expect(k8sClient.Create(ctx, candidate)).To(Succeed())

	exp := newTestExperiment(expName, project.Name, candidate.Name)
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

// markJobTerminal patches the named Job's status to a terminal Complete or
// Failed condition. Unlike task_controller_test.go's identical-looking (but
// error-swallowing, `_ = ...Patch(...)`) precedent, this asserts the patch
// succeeds — envtest's real apiserver validates a finished Job's status
// (StartTime/CompletionTime required, and Complete=True requires an
// accompanying SuccessCriteriaMet=True condition), so all three are stamped
// regardless of outcome. DeferCleanup deletes the Job at the end of the
// spec — envtest runs no garbage collector, and the namespace-wide
// in-flight-1 concurrency gate (systemExperimentInFlightCount) would
// otherwise starve every later spec's dispatch (the 55-04-SUMMARY.md
// precedent this file's own reachRunning helper is subject to as well).
func markJobTerminal(jobName string, complete bool) {
	var job batchv1.Job
	Expect(k8sClient.Get(ctx, client.ObjectKey{Namespace: "default", Name: jobName}, &job)).To(Succeed())
	patch := client.MergeFrom(job.DeepCopy())
	now := metav1.Now()
	job.Status.StartTime = &now
	if complete {
		job.Status.CompletionTime = &now
		job.Status.Conditions = []batchv1.JobCondition{
			{Type: batchv1.JobSuccessCriteriaMet, Status: corev1.ConditionTrue},
			{Type: batchv1.JobComplete, Status: corev1.ConditionTrue},
		}
	} else {
		// completionTime is only valid alongside Complete=True; a Failed job
		// needs its own FailureTarget=True precursor condition instead.
		job.Status.Conditions = []batchv1.JobCondition{
			{Type: batchv1.JobFailureTarget, Status: corev1.ConditionTrue},
			{Type: batchv1.JobFailed, Status: corev1.ConditionTrue},
		}
	}
	Expect(k8sClient.Status().Patch(ctx, &job, patch)).To(Succeed())
	DeferCleanup(func() { Expect(k8sClient.Delete(ctx, &job)).To(Succeed()) })
}

var _ = Describe("ExperimentReconciler Running-phase completion", func() {
	It("parks at AwaitingApproval with a full evidence packet and a settled reservation when the stub reader returns APPROVED", func() {
		deps := newTestExperimentDeps("tide-verifier:test", 50)
		deps.VerifierOut = stubVerifierOutReader{out: pkgdispatch.EnvelopeOut{
			Verdict: &pkgdispatch.GateDecision{Verdict: pkgdispatch.VerdictApproved, Summary: "candidate matches baseline"},
			Usage:   pkgdispatch.Usage{EstimatedCostCents: 42},
		}}

		r, exp, jobName := reachRunning(deps, "proj-completion-approved", "cand-completion-approved", "exp-completion-approved")
		markJobTerminal(jobName, true)

		_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(exp)})
		Expect(err).NotTo(HaveOccurred())

		var got tideprojectv1alpha3.SystemExperiment
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(exp), &got)).To(Succeed())
		Expect(got.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseAwaitingApproval))
		Expect(got.Status.Evaluation).NotTo(BeNil())
		Expect(got.Status.Evaluation.Decision).To(Equal("APPROVED"))
		Expect(got.Status.CostCents).To(Equal(int64(42)))

		cond := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionWaveOrLevelPaused)
		Expect(cond).NotTo(BeNil())
		Expect(cond.Reason).To(Equal(tideprojectv1alpha3.ReasonAwaitingApproval))
		Expect(cond.Message).To(ContainSubstring("--system"))

		Expect(deps.EvalReservations.TotalReserved()).To(Equal(int64(0)))

		spend, sErr := SumSettledEvalSpend(ctx, k8sClient, "default", "proj-completion-approved")
		Expect(sErr).NotTo(HaveOccurred())
		Expect(spend).To(Equal(int64(42)))
	})

	It("fails with EvidenceRejected and the evidence packet recorded when the stub reader returns BLOCKED", func() {
		deps := newTestExperimentDeps("tide-verifier:test", 50)
		deps.VerifierOut = stubVerifierOutReader{out: pkgdispatch.EnvelopeOut{
			Verdict: &pkgdispatch.GateDecision{Verdict: pkgdispatch.VerdictBlocked, Summary: "candidate regressed"},
			Usage:   pkgdispatch.Usage{EstimatedCostCents: 42},
		}}

		r, exp, jobName := reachRunning(deps, "proj-completion-blocked", "cand-completion-blocked", "exp-completion-blocked")
		markJobTerminal(jobName, true)

		_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(exp)})
		Expect(err).NotTo(HaveOccurred())

		var got tideprojectv1alpha3.SystemExperiment
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(exp), &got)).To(Succeed())
		Expect(got.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseFailed))
		Expect(got.Status.ExitReason).To(Equal("EvidenceRejected"))
		Expect(got.Status.Evaluation).NotTo(BeNil())
		Expect(got.Status.Evaluation.Decision).To(Equal("BLOCKED"))
		Expect(got.Status.CostCents).To(Equal(int64(42)))

		Expect(deps.EvalReservations.TotalReserved()).To(Equal(int64(0)))
	})

	It("fails with VerifierEnvelopeUnreadable and a BLOCKED fail-closed record when the stub reader returns an error", func() {
		deps := newTestExperimentDeps("tide-verifier:test", 50)
		deps.VerifierOut = stubVerifierOutReader{err: context.DeadlineExceeded}

		r, exp, jobName := reachRunning(deps, "proj-completion-unreadable", "cand-completion-unreadable", "exp-completion-unreadable")
		markJobTerminal(jobName, false)

		_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(exp)})
		Expect(err).NotTo(HaveOccurred())

		var got tideprojectv1alpha3.SystemExperiment
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(exp), &got)).To(Succeed())
		Expect(got.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseFailed))
		Expect(got.Status.ExitReason).To(Equal("VerifierEnvelopeUnreadable"))
		Expect(got.Status.Evaluation).NotTo(BeNil())
		Expect(got.Status.Evaluation.Decision).To(Equal("BLOCKED"))
		Expect(got.Status.CostCents).To(Equal(int64(0)))

		Expect(deps.EvalReservations.TotalReserved()).To(Equal(int64(0)))
	})

	It("is idempotent: a second reconcile after park leaves the evidence packet unchanged and never double-settles", func() {
		deps := newTestExperimentDeps("tide-verifier:test", 50)
		deps.VerifierOut = stubVerifierOutReader{out: pkgdispatch.EnvelopeOut{
			Verdict: &pkgdispatch.GateDecision{Verdict: pkgdispatch.VerdictApproved, Summary: "candidate matches baseline"},
			Usage:   pkgdispatch.Usage{EstimatedCostCents: 42},
		}}

		r, exp, jobName := reachRunning(deps, "proj-completion-idempotent", "cand-completion-idempotent", "exp-completion-idempotent")
		markJobTerminal(jobName, true)

		_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(exp)})
		Expect(err).NotTo(HaveOccurred())

		var first tideprojectv1alpha3.SystemExperiment
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(exp), &first)).To(Succeed())
		Expect(first.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseAwaitingApproval))
		Expect(deps.EvalReservations.TotalReserved()).To(Equal(int64(0)))

		// Second reconcile: the idempotency guard (Status.Evaluation != nil)
		// must make this a pure no-op — no re-settle, no rewritten packet.
		_, err = r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(exp)})
		Expect(err).NotTo(HaveOccurred())

		var second tideprojectv1alpha3.SystemExperiment
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(exp), &second)).To(Succeed())
		Expect(second.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseAwaitingApproval))
		Expect(second.Status.Evaluation.CompletedAt).To(Equal(first.Status.Evaluation.CompletedAt))
		Expect(second.Status.CostCents).To(Equal(first.Status.CostCents))
		Expect(deps.EvalReservations.TotalReserved()).To(Equal(int64(0)))
	})

	It("consumes the verdict from a still-readable envelope when the evaluator Job was TTL-GC'd before consumption", func() {
		deps := newTestExperimentDeps("tide-verifier:test", 50)
		deps.VerifierOut = stubVerifierOutReader{out: pkgdispatch.EnvelopeOut{
			Verdict: &pkgdispatch.GateDecision{Verdict: pkgdispatch.VerdictApproved, Summary: "candidate matches baseline"},
			Usage:   pkgdispatch.Usage{EstimatedCostCents: 42},
		}}

		r, exp, jobName := reachRunning(deps, "proj-ttlgc-readable", "cand-ttlgc-readable", "exp-ttlgc-readable")

		// Simulate the TTL controller deleting the completed Job before any
		// reconcile consumed the verdict (manager down across the 600s TTL).
		var job batchv1.Job
		Expect(k8sClient.Get(ctx, client.ObjectKey{Namespace: "default", Name: jobName}, &job)).To(Succeed())
		// Background propagation: envtest runs no GC — a default (orphan-
		// finalizer) delete would leave the Job visible in a Terminating
		// state instead of actually removing it.
		Expect(k8sClient.Delete(ctx, &job, client.PropagationPolicy(metav1.DeletePropagationBackground))).To(Succeed())

		_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(exp)})
		Expect(err).NotTo(HaveOccurred())

		var got tideprojectv1alpha3.SystemExperiment
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(exp), &got)).To(Succeed())
		Expect(got.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseAwaitingApproval))
		Expect(got.Status.CostCents).To(Equal(int64(42)))
		Expect(deps.EvalReservations.TotalReserved()).To(Equal(int64(0)))
	})

	It("requeues instead of failing while a missing evaluator Job is inside the informer-lag grace fence", func() {
		deps := newTestExperimentDeps("tide-verifier:test", 50)
		deps.VerifierOut = stubVerifierOutReader{err: context.DeadlineExceeded}

		r, exp, jobName := reachRunning(deps, "proj-jobmissing-grace", "cand-jobmissing-grace", "exp-jobmissing-grace")
		var job batchv1.Job
		Expect(k8sClient.Get(ctx, client.ObjectKey{Namespace: "default", Name: jobName}, &job)).To(Succeed())
		// Background propagation: envtest runs no GC — a default (orphan-
		// finalizer) delete would leave the Job visible in a Terminating
		// state instead of actually removing it.
		Expect(k8sClient.Delete(ctx, &job, client.PropagationPolicy(metav1.DeletePropagationBackground))).To(Succeed())

		// The Running condition was stamped moments ago — a NotFound here is
		// still plausibly informer lag, so the experiment must NOT fail
		// closed yet; it polls.
		res, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(exp)})
		Expect(err).NotTo(HaveOccurred())
		Expect(res.RequeueAfter).To(BeNumerically(">", 0))

		var got tideprojectv1alpha3.SystemExperiment
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(exp), &got)).To(Succeed())
		Expect(got.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseRunning))
	})

	It("fails closed as VerifierEnvelopeUnreadable when the Job is gone beyond the grace fence and the envelope is unreadable", func() {
		deps := newTestExperimentDeps("tide-verifier:test", 50)
		deps.VerifierOut = stubVerifierOutReader{err: context.DeadlineExceeded}

		r, exp, jobName := reachRunning(deps, "proj-jobmissing-failclosed", "cand-jobmissing-failclosed", "exp-jobmissing-failclosed")
		var job batchv1.Job
		Expect(k8sClient.Get(ctx, client.ObjectKey{Namespace: "default", Name: jobName}, &job)).To(Succeed())
		// Background propagation: envtest runs no GC — a default (orphan-
		// finalizer) delete would leave the Job visible in a Terminating
		// state instead of actually removing it.
		Expect(k8sClient.Delete(ctx, &job, client.PropagationPolicy(metav1.DeletePropagationBackground))).To(Succeed())

		// Backdate the Running condition past the grace fence — informer lag
		// is no longer a plausible explanation for the missing Job.
		var cur tideprojectv1alpha3.SystemExperiment
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(exp), &cur)).To(Succeed())
		agePatch := client.MergeFrom(cur.DeepCopy())
		for i := range cur.Status.Conditions {
			if cur.Status.Conditions[i].Type == tideprojectv1alpha3.ConditionRunning {
				cur.Status.Conditions[i].LastTransitionTime = metav1.NewTime(time.Now().Add(-10 * time.Minute))
			}
		}
		Expect(k8sClient.Status().Patch(ctx, &cur, agePatch)).To(Succeed())

		_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(exp)})
		Expect(err).NotTo(HaveOccurred())

		var got tideprojectv1alpha3.SystemExperiment
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(exp), &got)).To(Succeed())
		Expect(got.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseFailed))
		Expect(got.Status.ExitReason).To(Equal("VerifierEnvelopeUnreadable"))
		Expect(got.Status.Evaluation).NotTo(BeNil())
		Expect(got.Status.Evaluation.Decision).To(Equal("BLOCKED"))
		Expect(deps.EvalReservations.TotalReserved()).To(Equal(int64(0)))

		cond := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionFailed)
		Expect(cond).NotTo(BeNil())
		Expect(cond.Message).To(ContainSubstring("no longer exists"))
	})
})
