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

// Plan 51-05 Task 1 — tests for VerifyHalt condition vocabulary + shared helpers.
// Tests: checkVerifyHalt, setVerifyHaltIfNeeded. Mirrors failure_halt_test.go,
// diverging only where setVerifyHaltIfNeeded's trigger diverges from
// setFailureHaltIfNeeded's (no FailureProfile gate — the exhaustion trigger
// lives at the Plan 07 call site, not inside this helper).
package controller

import (
	"context"
	"fmt"
	"testing"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	batchv1 "k8s.io/api/batch/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
)

// ---------- checkVerifyHalt ----------

func TestCheckVerifyHalt_TrueWhenConditionPresent(t *testing.T) {
	project := &tideprojectv1alpha3.Project{}
	meta.SetStatusCondition(&project.Status.Conditions, metav1.Condition{
		Type:               tideprojectv1alpha3.ConditionVerifyHalt,
		Status:             metav1.ConditionTrue,
		Reason:             tideprojectv1alpha3.ReasonVerifyExhausted,
		LastTransitionTime: metav1.Now(),
	})
	if !checkVerifyHalt(project) {
		t.Error("expected checkVerifyHalt=true when VerifyHalt=True condition present")
	}
}

func TestCheckVerifyHalt_FalseWhenConditionAbsent(t *testing.T) {
	project := &tideprojectv1alpha3.Project{}
	if checkVerifyHalt(project) {
		t.Error("expected checkVerifyHalt=false when no conditions")
	}
}

func TestCheckVerifyHalt_FalseForNilProject(t *testing.T) {
	if checkVerifyHalt(nil) {
		t.Error("expected checkVerifyHalt=false for nil project")
	}
}

// ---------- setVerifyHaltIfNeeded ----------

// Divergence from setFailureHaltIfNeeded: there is no FailureProfile gate.
// Exhaustion stamps the halt regardless of profile — the exhaustion trigger
// lives at the Plan 07 call site, not inside this helper.
func TestSetVerifyHaltIfNeeded_NoFailureProfileGate_StampsUnderStrictProfile(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: "strict-project", Namespace: "default"},
		Spec: tideprojectv1alpha3.ProjectSpec{
			SchemaRevision: "v1alpha3",
			TargetRepo:     "https://example.com/repo.git",
			FailureProfile: tideprojectv1alpha3.FailureProfileStrict,
		},
	}
	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project).
		WithStatusSubresource(project).
		Build()

	if err := setVerifyHaltIfNeeded(context.Background(), c, project, time.Time{}); err != nil {
		t.Fatalf("setVerifyHaltIfNeeded: %v", err)
	}

	var got tideprojectv1alpha3.Project
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: "strict-project"}, &got); err != nil {
		t.Fatalf("get project: %v", err)
	}
	cond := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionVerifyHalt)
	if cond == nil || cond.Status != metav1.ConditionTrue {
		t.Errorf("expected VerifyHalt=True even under strict profile (no FailureProfile gate); got %v", cond)
	}
	if cond.Reason != tideprojectv1alpha3.ReasonVerifyExhausted {
		t.Errorf("expected Reason=%q; got %q", tideprojectv1alpha3.ReasonVerifyExhausted, cond.Reason)
	}
}

func TestSetVerifyHaltIfNeeded_IdempotentSecondCall(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: "idem-project", Namespace: "default"},
		Spec: tideprojectv1alpha3.ProjectSpec{
			SchemaRevision: "v1alpha3",
			TargetRepo:     "https://example.com/repo.git",
		},
	}
	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project).
		WithStatusSubresource(project).
		Build()

	// First call stamps the condition.
	if err := setVerifyHaltIfNeeded(context.Background(), c, project, time.Time{}); err != nil {
		t.Fatalf("first setVerifyHaltIfNeeded: %v", err)
	}

	// Re-fetch so the in-memory object is fresh.
	var refreshed tideprojectv1alpha3.Project
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: "idem-project"}, &refreshed); err != nil {
		t.Fatalf("re-get project: %v", err)
	}

	// Second call must be a no-op (no patch churn).
	if err := setVerifyHaltIfNeeded(context.Background(), c, &refreshed, time.Time{}); err != nil {
		t.Fatalf("second setVerifyHaltIfNeeded: %v", err)
	}

	var got tideprojectv1alpha3.Project
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: "idem-project"}, &got); err != nil {
		t.Fatalf("get project after idempotent call: %v", err)
	}
	cond := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionVerifyHalt)
	if cond == nil || cond.Status != metav1.ConditionTrue {
		t.Errorf("expected VerifyHalt=True after idempotent second call; got %v", cond)
	}
}

func TestSetVerifyHaltIfNeeded_NilProject_NoOp(t *testing.T) {
	s := fakeSchemeWithAll(t)
	c := fake.NewClientBuilder().WithScheme(s).Build()
	// Must not panic and must return nil.
	if err := setVerifyHaltIfNeeded(context.Background(), c, nil, time.Time{}); err != nil {
		t.Fatalf("expected nil error for nil project; got %v", err)
	}
}

// CR-02 resume time-fence: an exhaustion that predates AnnotationVerifyResumedAt
// is a pre-resume straggler and must NOT re-stamp the halt.
func TestSetVerifyHaltIfNeeded_StaleExhaustionBeforeResume_NoOp(t *testing.T) {
	s := fakeSchemeWithAll(t)
	resumedAt := time.Now()
	project := &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "fenced-project",
			Namespace: "default",
			Annotations: map[string]string{
				tideprojectv1alpha3.AnnotationVerifyResumedAt: resumedAt.UTC().Format(time.RFC3339),
			},
		},
		Spec: tideprojectv1alpha3.ProjectSpec{
			SchemaRevision: "v1alpha3",
			TargetRepo:     "https://example.com/repo.git",
		},
	}
	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project).
		WithStatusSubresource(project).
		Build()

	// Exhaustion completed an hour before the resume fence → no re-stamp.
	stale := resumedAt.Add(-time.Hour)
	if err := setVerifyHaltIfNeeded(context.Background(), c, project, stale); err != nil {
		t.Fatalf("setVerifyHaltIfNeeded (stale): %v", err)
	}

	var got tideprojectv1alpha3.Project
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: "fenced-project"}, &got); err != nil {
		t.Fatalf("get project: %v", err)
	}
	cond := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionVerifyHalt)
	if cond != nil && cond.Status == metav1.ConditionTrue {
		t.Errorf("expected NO VerifyHalt for pre-resume straggler; got %+v", cond)
	}
}

// CR-02: a fresh exhaustion AFTER the resume fence must still stamp the halt.
func TestSetVerifyHaltIfNeeded_FreshExhaustionAfterResume_Stamps(t *testing.T) {
	s := fakeSchemeWithAll(t)
	resumedAt := time.Now()
	project := &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "fresh-project",
			Namespace: "default",
			Annotations: map[string]string{
				tideprojectv1alpha3.AnnotationVerifyResumedAt: resumedAt.UTC().Format(time.RFC3339),
			},
		},
		Spec: tideprojectv1alpha3.ProjectSpec{
			SchemaRevision: "v1alpha3",
			TargetRepo:     "https://example.com/repo.git",
		},
	}
	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project).
		WithStatusSubresource(project).
		Build()

	fresh := resumedAt.Add(time.Hour)
	if err := setVerifyHaltIfNeeded(context.Background(), c, project, fresh); err != nil {
		t.Fatalf("setVerifyHaltIfNeeded (fresh): %v", err)
	}

	var got tideprojectv1alpha3.Project
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: "fresh-project"}, &got); err != nil {
		t.Fatalf("get project: %v", err)
	}
	cond := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionVerifyHalt)
	if cond == nil || cond.Status != metav1.ConditionTrue {
		t.Errorf("expected VerifyHalt=True for fresh post-resume exhaustion; got %v", cond)
	}
}

// CR-02: an unparseable resume annotation fails closed toward stamping.
func TestSetVerifyHaltIfNeeded_UnparseableResumeAnnotation_FallsThroughToStamp(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "unparseable-project",
			Namespace: "default",
			Annotations: map[string]string{
				tideprojectv1alpha3.AnnotationVerifyResumedAt: "not-a-timestamp",
			},
		},
		Spec: tideprojectv1alpha3.ProjectSpec{
			SchemaRevision: "v1alpha3",
			TargetRepo:     "https://example.com/repo.git",
		},
	}
	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project).
		WithStatusSubresource(project).
		Build()

	if err := setVerifyHaltIfNeeded(context.Background(), c, project, time.Now()); err != nil {
		t.Fatalf("setVerifyHaltIfNeeded: %v", err)
	}

	var got tideprojectv1alpha3.Project
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: "unparseable-project"}, &got); err != nil {
		t.Fatalf("get project: %v", err)
	}
	cond := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionVerifyHalt)
	if cond == nil || cond.Status != metav1.ConditionTrue {
		t.Errorf("expected VerifyHalt=True on unparseable annotation (fail-closed); got %v", cond)
	}
}

// ---------- ESC-03 regression extension: the newly-verified levels (Phase 52 Plan 10) ----------

// Envtest Ginkgo spec (not a plain testing.T function) so it is genuinely
// exercised by `--ginkgo.focus='LevelVerify|VerifyHalt'` — a plain Test*
// function above would never run under that flag, since -run TestControllers
// only selects the package's sole Ginkgo entry point (51-01-SUMMARY.md's
// documented vacuous-focus finding). Mirrors co_occurring_holds_test.go's
// TestVerifyHalt_DistinctClass_LeavesFailureAndSiblingPhaseUntouched (the
// Task-level ESC-03 precedent) one level up: drives a REAL phase-level
// VerifyHalt through the newly-wired maybeRunLevelVerify seam (not a direct
// setVerifyHaltIfNeeded call) and asserts a SIBLING Phase's status is
// untouched, ConditionFailureHalt is absent, and Project.Status.Phase
// (conservative-profile propagation's own read) is untouched.
var _ = Describe("VerifyHalt at the newly-verified levels (Phase 52 Plan 10, ESC-03 regression)", Label("envtest", "phase52", "esc03"), func() {
	ctx := context.Background()

	It("a Phase-level VerifyHalt (escalate + BLOCKED) leaves a sibling Phase's status untouched and never stamps ConditionFailureHalt", func() {
		const projName, msName, phaseName, siblingName = "vh-proj-esc03", "vh-ms-esc03", "vh-ph-esc03", "vh-ph-esc03-sibling"
		makeVerifyLevelProject(projName, tideprojectv1alpha3.VerificationDefaults{
			Phase: &tideprojectv1alpha3.VerificationSpec{
				Phase:        "Locked",
				Version:      1,
				GateCommand:  "make test-phase-gate",
				OnExhaustion: "escalate",
			},
		}, tideprojectv1alpha3.Gates{})
		defer cleanupLevelVerifyObjects(projName, msName, phaseName, phaseName+"-child", siblingName)

		makeVerifyMilestone(msName, projName)
		makeVerifyPhase(phaseName, msName)

		// The sibling Phase is an unrelated, independent Phase under the SAME
		// Milestone — declared Pending and never touched by any reconcile in
		// this spec. ESC-03's invariant: a VerifyHalt stamped for phaseName
		// must never reach this object.
		sibling := makeVerifyPhase(siblingName, msName)

		envReader := newMapEnvReader()
		r := newVerifyDispatchPhaseReconciler(envReader)
		ph := driveToPhaseVerifying(ctx, r, envReader, phaseName, msName, projName)
		Expect(ph.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseVerifying))

		envReader.SetOut(string(ph.UID), pkgdispatch.EnvelopeOut{
			CompletedAt: time.Now(),
			Verdict:     &pkgdispatch.GateDecision{Verdict: pkgdispatch.VerdictBlocked, Summary: "phase outcome unverifiable"},
		})
		completeLevelVerifierJob(ctx, "phase", string(ph.UID), 1)

		name := types.NamespacedName{Name: phaseName, Namespace: "default"}
		_, err := r.Reconcile(ctx, reconcile.Request{NamespacedName: name})
		Expect(err).NotTo(HaveOccurred())

		Expect(k8sClient.Get(ctx, name, ph)).To(Succeed())
		Expect(ph.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseVerifyHalted),
			"onExhaustion:escalate + BLOCKED must halt VerifyHalted at the Phase level")

		var project tideprojectv1alpha3.Project
		Expect(k8sClient.Get(ctx, types.NamespacedName{Name: projName, Namespace: "default"}, &project)).To(Succeed())
		Expect(checkVerifyHalt(&project)).To(BeTrue(), "expected project-wide ConditionVerifyHalt=True")
		Expect(checkFailureHalt(&project)).To(BeFalse(),
			"VerifyHalt must never imply/stamp FailureHalt — distinct halt class (ESC-03), same invariant one level up from Task")
		Expect(project.Status.Phase).To(BeEmpty(),
			"Project.Status.Phase must stay untouched by a Phase-level VerifyHalt — conservative-profile FailureHalt propagation reads this field, not ConditionVerifyHalt")

		var gotSibling tideprojectv1alpha3.Phase
		Expect(k8sClient.Get(ctx, types.NamespacedName{Name: siblingName, Namespace: "default"}, &gotSibling)).To(Succeed())
		Expect(gotSibling.Status.Phase).To(Equal(sibling.Status.Phase),
			"a Phase-level VerifyHalt must never reach a sibling Phase's status — wave-sibling semantics stay untouched (ESC-03)")
		Expect(gotSibling.Status.Phase).NotTo(Equal(tideprojectv1alpha3.LevelPhaseVerifyHalted))

		var verifierJob batchv1.Job
		siblingVerifierJobName := podjob.VerifierJobName("phase", string(gotSibling.UID), 1)
		err = k8sClient.Get(ctx, types.NamespacedName{Name: siblingVerifierJobName, Namespace: "default"}, &verifierJob)
		Expect(apierrors.IsNotFound(err)).To(BeTrue(), "the sibling Phase must never have a verifier Job dispatched against it")
	})

	It("recovers an interrupted Project halt write after restart and blocks sibling planner dispatch", func() {
		const projName, msName, phaseName, siblingName = "vh-proj-recovery", "vh-ms-recovery", "vh-ph-recovery", "vh-ph-recovery-sibling"
		makeVerifyLevelProject(projName, tideprojectv1alpha3.VerificationDefaults{
			Phase: &tideprojectv1alpha3.VerificationSpec{
				Phase:        "Locked",
				Version:      1,
				GateCommand:  "make test-phase-gate",
				OnExhaustion: "escalate",
			},
		}, tideprojectv1alpha3.Gates{})
		defer cleanupLevelVerifyObjects(projName, msName, phaseName, phaseName+"-child", siblingName)

		makeVerifyMilestone(msName, projName)
		makeVerifyPhase(phaseName, msName)

		// The sibling Phase is an unrelated, independent Phase under the SAME
		// Milestone. It starts Pending; below we reconcile it under the hold
		// and after resume to prove that the hold controls actual dispatch.
		sibling := makeVerifyPhase(siblingName, msName)

		envReader := newMapEnvReader()
		r := newVerifyDispatchPhaseReconciler(envReader)
		ph := driveToPhaseVerifying(ctx, r, envReader, phaseName, msName, projName)
		Expect(ph.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseVerifying))

		envReader.SetOut(string(ph.UID), pkgdispatch.EnvelopeOut{
			CompletedAt: time.Now().Add(-time.Minute),
			Verdict:     &pkgdispatch.GateDecision{Verdict: pkgdispatch.VerdictBlocked, Summary: "phase outcome unverifiable"},
		})
		completeLevelVerifierJob(ctx, "phase", string(ph.UID), 1)

		name := types.NamespacedName{Name: phaseName, Namespace: "default"}
		failing := &haltWriteFailureClient{Client: r.Client}
		r.Client = failing
		_, err := r.Reconcile(ctx, reconcile.Request{NamespacedName: name})
		Expect(err).To(MatchError(ContainSubstring("injected Project halt write failure")))
		Expect(failing.failed).To(BeTrue())
		var before tideprojectv1alpha3.Project
		Expect(k8sClient.Get(ctx, client.ObjectKey{Name: projName, Namespace: "default"}, &before)).To(Succeed())
		Expect(checkVerifyHalt(&before)).To(BeFalse())
		// A new reconciler has no in-memory knowledge of the failed write.
		// Its ordinary cached client must recover from persisted terminal state.
		r = newVerifyDispatchPhaseReconciler(envReader)
		Eventually(func(g Gomega) {
			_, retryErr := r.Reconcile(ctx, reconcile.Request{NamespacedName: name})
			g.Expect(retryErr).NotTo(HaveOccurred())
			g.Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(&before), &before)).To(Succeed())
			g.Expect(checkVerifyHalt(&before)).To(BeTrue())
		}, 10*time.Second, 100*time.Millisecond).Should(Succeed())

		Expect(k8sClient.Get(ctx, name, ph)).To(Succeed())
		Expect(ph.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseVerifyHalted),
			"onExhaustion:escalate + BLOCKED must halt VerifyHalted at the Phase level")

		var project tideprojectv1alpha3.Project
		Expect(k8sClient.Get(ctx, types.NamespacedName{Name: projName, Namespace: "default"}, &project)).To(Succeed())
		Expect(checkVerifyHalt(&project)).To(BeTrue(), "expected project-wide ConditionVerifyHalt=True")
		Expect(checkFailureHalt(&project)).To(BeFalse(),
			"VerifyHalt must never imply/stamp FailureHalt — distinct halt class (ESC-03), same invariant one level up from Task")
		Expect(project.Status.Phase).To(BeEmpty(),
			"Project.Status.Phase must stay untouched by a Phase-level VerifyHalt — conservative-profile FailureHalt propagation reads this field, not ConditionVerifyHalt")

		Eventually(func(g Gomega) {
			var cached tideprojectv1alpha3.Project
			g.Expect(mgrClient.Get(ctx, client.ObjectKeyFromObject(&project), &cached)).To(Succeed())
			g.Expect(checkVerifyHalt(&cached)).To(BeTrue())
		}, 10*time.Second, 100*time.Millisecond).Should(Succeed())
		siblingKey := client.ObjectKeyFromObject(sibling)
		// Allow ordinary cached-client conflicts to retry as the workqueue does.
		Eventually(func(g Gomega) {
			result, siblingErr := r.Reconcile(ctx, reconcile.Request{NamespacedName: siblingKey})
			g.Expect(siblingErr).NotTo(HaveOccurred())
			g.Expect(result.RequeueAfter).To(Equal(30 * time.Second))
		}, 10*time.Second, 100*time.Millisecond).Should(Succeed())
		var plannerJob batchv1.Job
		plannerKey := client.ObjectKey{Namespace: "default", Name: fmt.Sprintf("tide-phase-%s-1", sibling.UID)}
		Expect(apierrors.IsNotFound(k8sClient.Get(ctx, plannerKey, &plannerJob))).To(BeTrue(), "recovered hold must block an actual planner Job")

		var gotSibling tideprojectv1alpha3.Phase
		Expect(k8sClient.Get(ctx, types.NamespacedName{Name: siblingName, Namespace: "default"}, &gotSibling)).To(Succeed())
		Expect(gotSibling.Status.Phase).To(Equal(sibling.Status.Phase),
			"a Phase-level VerifyHalt must never reach a sibling Phase's status — wave-sibling semantics stay untouched (ESC-03)")
		Expect(gotSibling.Status.Phase).NotTo(Equal(tideprojectv1alpha3.LevelPhaseVerifyHalted))

		var verifierJob batchv1.Job
		siblingVerifierJobName := podjob.VerifierJobName("phase", string(gotSibling.UID), 1)
		err = k8sClient.Get(ctx, types.NamespacedName{Name: siblingVerifierJobName, Namespace: "default"}, &verifierJob)
		Expect(apierrors.IsNotFound(err)).To(BeTrue(), "the sibling Phase must never have a verifier Job dispatched against it")
		// Positive control: the sibling is dispatchable once the operator
		// clears this hold; absence of a Job above is not a broken fixture.
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(&project), &project)).To(Succeed())
		project.Annotations = map[string]string{tideprojectv1alpha3.AnnotationVerifyResumedAt: time.Now().UTC().Format(time.RFC3339)}
		Expect(k8sClient.Update(ctx, &project)).To(Succeed())
		meta.RemoveStatusCondition(&project.Status.Conditions, tideprojectv1alpha3.ConditionVerifyHalt)
		Expect(k8sClient.Status().Update(ctx, &project)).To(Succeed())
		Eventually(func(g Gomega) {
			var cached tideprojectv1alpha3.Project
			g.Expect(mgrClient.Get(ctx, client.ObjectKeyFromObject(&project), &cached)).To(Succeed())
			g.Expect(checkVerifyHalt(&cached)).To(BeFalse())
			g.Expect(cached.Annotations[tideprojectv1alpha3.AnnotationVerifyResumedAt]).NotTo(BeEmpty())
		}, 10*time.Second, 100*time.Millisecond).Should(Succeed())
		_, err = r.Reconcile(ctx, reconcile.Request{NamespacedName: name})
		Expect(err).NotTo(HaveOccurred())
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(&project), &project)).To(Succeed())
		Expect(checkVerifyHalt(&project)).To(BeFalse(), "stale terminal verdict must not undo resume")
		Eventually(func(g Gomega) {
			_, siblingErr := r.Reconcile(ctx, reconcile.Request{NamespacedName: siblingKey})
			g.Expect(siblingErr).NotTo(HaveOccurred())
			g.Expect(k8sClient.Get(ctx, plannerKey, &plannerJob)).To(Succeed())
		}, 10*time.Second, 100*time.Millisecond).Should(Succeed())

	})
})

// Reject only the cross-object hold write; all reads and the durable level
// verdict use the real API server through the ordinary manager client.
type haltWriteFailureClient struct {
	client.Client
	failed bool
}

func (c *haltWriteFailureClient) Status() client.SubResourceWriter {
	return &haltWriteFailureStatus{SubResourceWriter: c.Client.Status(), owner: c}
}

type haltWriteFailureStatus struct {
	client.SubResourceWriter
	owner *haltWriteFailureClient
}

func (s *haltWriteFailureStatus) Patch(ctx context.Context, obj client.Object, patch client.Patch, opts ...client.SubResourcePatchOption) error {
	if p, ok := obj.(*tideprojectv1alpha3.Project); ok && checkVerifyHalt(p) && !s.owner.failed {
		s.owner.failed = true
		return fmt.Errorf("injected Project halt write failure")
	}
	return s.SubResourceWriter.Patch(ctx, obj, patch, opts...)
}
