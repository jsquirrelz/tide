/*
Copyright 2026 TIDE Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0
*/

// Phase 31 Plan 03 envtest — ADOPT-02 (accrual) and ADOPT-04 (exactly-once across TTL-GC).
//
// Covers the three child-level planner budget rollup sites:
//   - MilestoneRolledUpUID gating budget.RollUpUsage in milestone_controller.go
//   - PhaseRolledUpUID gating budget.RollUpUsage in phase_controller.go
//   - PlanRolledUpUID gating budget.RollUpUsage in plan_controller.go (D-03a new)
//
// ADOPT-02: after the first planner Job completion, Project.Status.Budget.CostSpentCents
// and TokensSpent increase by the stubbed Usage, and the level-specific marker is set.
//
// ADOPT-04: after a second post-TTL-GC completion call (isFirstCompletion=true again,
// reporter Job gone), CostSpentCents is unchanged — the durable marker is the sole guard.
//
// Test approach: set ReporterImage="" so spawnReporterIfNeeded returns (true, nil) —
// isFirstCompletion=true on every call without requiring a PVC. This is the correct
// simulation of the post-TTL-GC condition: the reporter Job is absent so isFirstCompletion
// flips back to true, and the level marker is the SOLE guard against double-count.
package controller

import (
	"context"
	"fmt"
	"testing"
	"time"

	batchv1 "k8s.io/api/batch/v1"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
)

func TestChildPlannerRollupRecovery(t *testing.T) {
	for _, level := range []string{"milestone", "phase", "plan"} {
		for _, failure := range []string{"stale_snapshot", "project_response_lost", "child_marker_failed"} {
			t.Run(level+"/"+failure, func(t *testing.T) {
				ctx := context.Background()
				scheme := runtime.NewScheme()
				if err := batchv1.AddToScheme(scheme); err != nil {
					t.Fatal(err)
				}
				if err := tideprojectv1alpha3.AddToScheme(scheme); err != nil {
					t.Fatal(err)
				}
				project := &tideprojectv1alpha3.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", Namespace: "fixture", UID: "project-uid"}}
				ms := &tideprojectv1alpha3.Milestone{ObjectMeta: metav1.ObjectMeta{Name: "milestone", Namespace: "fixture", UID: "milestone-uid"},
					Spec: tideprojectv1alpha3.MilestoneSpec{ProjectRef: project.Name}}
				ph := &tideprojectv1alpha3.Phase{ObjectMeta: metav1.ObjectMeta{Name: "phase", Namespace: "fixture", UID: "phase-uid"},
					Spec: tideprojectv1alpha3.PhaseSpec{MilestoneRef: ms.Name}}
				plan := &tideprojectv1alpha3.Plan{ObjectMeta: metav1.ObjectMeta{Name: "plan", Namespace: "fixture", UID: "plan-uid"},
					Spec: tideprojectv1alpha3.PlanSpec{PhaseRef: ph.Name}}
				base := fake.NewClientBuilder().WithScheme(scheme).WithObjects(project, ms, ph, plan).
					WithStatusSubresource(project, ms, ph, plan).
					WithIndex(&tideprojectv1alpha3.Task{}, taskPlanRefIndexKey, func(obj client.Object) []string {
						return []string{obj.(*tideprojectv1alpha3.Task).Spec.PlanRef}
					}).Build()
				source := map[string]client.Object{"milestone": ms, "phase": ph, "plan": plan}[level]
				if err := base.Get(ctx, client.ObjectKeyFromObject(source), source); err != nil {
					t.Fatal(err)
				}
				stale := source.DeepCopyObject().(client.Object)
				injected := false
				c := interceptor.NewClient(base, interceptor.Funcs{
					SubResourcePatch: func(ctx context.Context, cl client.Client, sub string, obj client.Object, patch client.Patch, opts ...client.SubResourcePatchOption) error {
						if !injected && failure == "project_response_lost" {
							if p, ok := obj.(*tideprojectv1alpha3.Project); ok && p.Status.Budget.CostSpentCents == 10 {
								injected = true
								if err := cl.SubResource(sub).Patch(ctx, obj, patch, opts...); err != nil {
									return err
								}
								return fmt.Errorf("fixture lost tally response")
							}
						}
						if !injected && failure == "child_marker_failed" && obj.GetUID() == source.GetUID() && childPlannerMarker(obj) != "" {
							injected = true
							return fmt.Errorf("fixture marker write unavailable")
						}
						return cl.SubResource(sub).Patch(ctx, obj, patch, opts...)
					},
				})
				reader := newMapEnvReader()
				reader.SetOut(string(source.GetUID()), pkgdispatch.EnvelopeOut{TaskUID: string(source.GetUID()),
					Usage: pkgdispatch.Usage{InputTokens: 8, OutputTokens: 2, EstimatedCostCents: 10, CostUnknown: true}})
				deps := PlannerReconcilerDeps{EnvReader: reader}
				complete := func(obj client.Object) error {
					switch v := obj.(type) {
					case *tideprojectv1alpha3.Milestone:
						r := &MilestoneReconciler{Client: c, Scheme: scheme, Deps: deps}
						_, err := r.handleJobCompletion(ctx, v, nil)
						return err
					case *tideprojectv1alpha3.Phase:
						r := &PhaseReconciler{Client: c, Scheme: scheme, Deps: deps}
						_, err := r.handleJobCompletion(ctx, v, nil)
						return err
					default:
						r := &PlanReconciler{Client: c, Scheme: scheme, Deps: deps}
						_, err := r.handlePlannerJobCompletion(ctx, obj.(*tideprojectv1alpha3.Plan), nil)
						return err
					}
				}
				err := complete(source)
				if failure == "stale_snapshot" && err != nil {
					t.Fatal(err)
				}
				if failure != "stale_snapshot" && (err == nil || !injected) {
					t.Errorf("interrupted settlement must retry: injected=%v err=%v", injected, err)
				}
				if failure != "stale_snapshot" {
					if err := base.Get(ctx, client.ObjectKeyFromObject(source), stale); err != nil {
						t.Fatal(err)
					}
				}
				if err := complete(stale); err != nil {
					t.Fatal(err)
				}
				if err := base.Get(ctx, client.ObjectKeyFromObject(project), project); err != nil {
					t.Fatal(err)
				}
				if b := project.Status.Budget; b.PendingUsage != nil || b.CostSpentCents != 10 || b.TokensSpent != 10 || b.UnknownCostDispatches != 1 {
					t.Fatalf("one dispatch did not settle exactly once: %+v", b)
				}
				if err := base.Get(ctx, client.ObjectKeyFromObject(source), source); err != nil {
					t.Fatal(err)
				}
				if childPlannerMarker(source) != fmt.Sprintf("tide-%s-%s-1", level, source.GetUID()) {
					t.Fatalf("source acknowledgement missing: %s", childPlannerMarker(source))
				}
			})
		}
	}
}

func childPlannerMarker(obj client.Object) string {
	switch v := obj.(type) {
	case *tideprojectv1alpha3.Milestone:
		return v.Status.MilestoneRolledUpUID
	case *tideprojectv1alpha3.Phase:
		return v.Status.PhaseRolledUpUID
	case *tideprojectv1alpha3.Plan:
		return v.Status.PlanRolledUpUID
	default:
		return ""
	}
}

var _ = Describe("Planner settlement API fencing", Label("envtest"), func() {
	It("rejects a cached pre-ack marker after the Project pending record was cleared", func() {
		ctx := context.Background()
		project := childRollupProject(ctx, "settlement-api-fence")
		DeferCleanup(func() { cleanupChildRollupProject(ctx, project.Name) })
		source := &tideprojectv1alpha3.Milestone{ObjectMeta: metav1.ObjectMeta{Name: "settlement-api-source", Namespace: "default"},
			Spec: tideprojectv1alpha3.MilestoneSpec{ProjectRef: project.Name}}
		Expect(k8sClient.Create(ctx, source)).To(Succeed())
		DeferCleanup(func() { Expect(client.IgnoreNotFound(k8sClient.Delete(ctx, source))).To(Succeed()) })
		stale := source.DeepCopy()
		id := fmt.Sprintf("tide-milestone-%s-1", source.UID)
		usage := pkgdispatch.Usage{EstimatedCostCents: 10}
		Expect(budget.RollUpPlannerUsage(ctx, k8sClient, project, source, usage, id)).To(Succeed())
		apiClient, err := client.NewWithWatch(cfg, client.Options{Scheme: k8sClient.Scheme()})
		Expect(err).NotTo(HaveOccurred())
		cached := interceptor.NewClient(apiClient, interceptor.Funcs{
			Get: func(ctx context.Context, cl client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
				if ms, ok := obj.(*tideprojectv1alpha3.Milestone); ok {
					stale.DeepCopyInto(ms)
					return nil
				}
				return cl.Get(ctx, key, obj, opts...)
			},
		})
		err = budget.RollUpPlannerUsage(ctx, cached, project, stale, usage, id)
		Expect(apierrors.IsConflict(err)).To(BeTrue(), "the real API server must reject the stale conditional source write: %v", err)
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
		Expect(project.Status.Budget.CostSpentCents).To(Equal(int64(10)))
		Expect(project.Status.Budget.PendingUsage).To(BeNil())
	})

	It("recovers an interrupted charge after source deletion through Project reconciliation", func() {
		ctx := context.Background()
		project := childRollupProject(ctx, "settlement-api-recovery")
		DeferCleanup(func() { cleanupChildRollupProject(ctx, project.Name) })
		source := &tideprojectv1alpha3.Milestone{ObjectMeta: metav1.ObjectMeta{Name: "settlement-api-deleted", Namespace: "default"},
			Spec: tideprojectv1alpha3.MilestoneSpec{ProjectRef: project.Name}}
		Expect(k8sClient.Create(ctx, source)).To(Succeed())
		DeferCleanup(func() { Expect(client.IgnoreNotFound(k8sClient.Delete(ctx, source))).To(Succeed()) })
		apiClient, err := client.NewWithWatch(cfg, client.Options{Scheme: k8sClient.Scheme()})
		Expect(err).NotTo(HaveOccurred())
		interrupted := interceptor.NewClient(apiClient, interceptor.Funcs{
			SubResourcePatch: func(ctx context.Context, cl client.Client, sub string, obj client.Object, patch client.Patch, opts ...client.SubResourcePatchOption) error {
				if ms, ok := obj.(*tideprojectv1alpha3.Milestone); ok && ms.Status.MilestoneRolledUpUID != "" {
					return fmt.Errorf("fixture interrupted source acknowledgement")
				}
				return cl.SubResource(sub).Patch(ctx, obj, patch, opts...)
			},
		})
		id := fmt.Sprintf("tide-milestone-%s-1", source.UID)
		Expect(budget.RollUpPlannerUsage(ctx, interrupted, project, source, pkgdispatch.Usage{EstimatedCostCents: 10}, id)).NotTo(Succeed())
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
		Expect(project.Status.Budget.PendingUsage).NotTo(BeNil())
		Expect(k8sClient.Delete(ctx, source)).To(Succeed())
		r := &ProjectReconciler{Client: k8sClient, Scheme: k8sClient.Scheme(), SettlementReader: apiClient}
		_, err = r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(project)})
		Expect(err).NotTo(HaveOccurred())
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
		Expect(project.Status.Budget.CostSpentCents).To(Equal(int64(10)))
		Expect(project.Status.Budget.PendingUsage).To(BeNil())
	})
})

// childRollupProject creates a minimal auto-gated Project, waits for cache, and returns it.
func childRollupProject(ctx context.Context, name string) *tideprojectv1alpha3.Project {
	proj := &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default"},
		Spec: tideprojectv1alpha3.ProjectSpec{
			SchemaRevision: "v1alpha3",
			TargetRepo:     "https://github.com/example/child-rollup.git",
			Subagent:       tideprojectv1alpha3.SubagentConfig{Model: "claude-sonnet-4-6"},
			Gates:          tideprojectv1alpha3.Gates{Milestone: tideprojectv1alpha3.GatePolicy("auto")},
		},
	}
	Expect(k8sClient.Create(ctx, proj)).To(Succeed())
	waitForCacheSync(name, "default", &tideprojectv1alpha3.Project{})
	return proj
}

// cleanupChildRollupProject deletes the project (best-effort, removes finalizers first).
func cleanupChildRollupProject(ctx context.Context, name string) {
	p := &tideprojectv1alpha3.Project{}
	if err := k8sClient.Get(ctx, types.NamespacedName{Name: name, Namespace: "default"}, p); err == nil {
		p.Finalizers = nil
		_ = k8sClient.Update(ctx, p)
		_ = k8sClient.Delete(ctx, p)
	}
}

// refetchProject reloads a Project from the manager cache.
func refetchProject(ctx context.Context, name string) *tideprojectv1alpha3.Project {
	p := &tideprojectv1alpha3.Project{}
	Expect(mgrClient.Get(ctx, types.NamespacedName{Name: name, Namespace: "default"}, p)).To(Succeed())
	return p
}

// A direct status write is not immediately visible through the manager cache.
// Preserve the server-returned version instead of overwriting it with an older
// cached snapshot before the first completion call.
func waitForChildRollupVersion(ctx context.Context, obj client.Object) {
	version := obj.GetResourceVersion()
	Eventually(func(g Gomega) {
		g.Expect(mgrClient.Get(ctx, client.ObjectKeyFromObject(obj), obj)).To(Succeed())
		g.Expect(obj.GetResourceVersion()).To(Equal(version))
	}, 5*time.Second, 10*time.Millisecond).Should(Succeed())
}

// ─── Milestone level ─────────────────────────────────────────────────────────

var _ = Describe("ChildRollupIdempotency — Milestone level (ADOPT-02 + ADOPT-04)", Label("envtest", "heavy"), func() {
	ctx := context.Background()

	const (
		crMSProjName = "child-rollup-ms-proj"
		crMSName     = "child-rollup-ms"
	)

	var envReader *mapEnvReader

	BeforeEach(func() {
		childRollupProject(ctx, crMSProjName)
		envReader = newMapEnvReader()
	})

	AfterEach(func() {
		ms := &tideprojectv1alpha3.Milestone{}
		if err := k8sClient.Get(ctx, types.NamespacedName{Name: crMSName, Namespace: "default"}, ms); err == nil {
			ms.Finalizers = nil
			_ = k8sClient.Update(ctx, ms)
			_ = k8sClient.Delete(ctx, ms)
		}
		cleanupChildRollupProject(ctx, crMSProjName)
	})

	It("ADOPT-02+04: milestone rollup accrues on first call and is idempotent on second (TTL-GC simulation)", func() {
		// Create Milestone.
		ms := &tideprojectv1alpha3.Milestone{
			ObjectMeta: metav1.ObjectMeta{Name: crMSName, Namespace: "default"},
			Spec:       tideprojectv1alpha3.MilestoneSpec{ProjectRef: crMSProjName},
		}
		Expect(k8sClient.Create(ctx, ms)).To(Succeed())
		waitForCacheSync(crMSName, "default", &tideprojectv1alpha3.Milestone{})
		Expect(mgrClient.Get(ctx, types.NamespacedName{Name: crMSName, Namespace: "default"}, ms)).To(Succeed())

		// Set Status.Phase=Running so the reconcile path enters handleJobCompletion.
		statusPatch := client.MergeFrom(ms.DeepCopy())
		ms.Status.Phase = "Running"
		Expect(k8sClient.Status().Patch(ctx, ms, statusPatch)).To(Succeed())
		waitForChildRollupVersion(ctx, ms)

		const costCents = int64(37)
		const inputTokens = int64(1500)
		envReader.SetOut(string(ms.UID), pkgdispatch.EnvelopeOut{
			TaskUID:    string(ms.UID),
			ExitCode:   0,
			ChildCount: 0,
			Usage: pkgdispatch.Usage{
				InputTokens:        inputTokens,
				OutputTokens:       300,
				EstimatedCostCents: costCents,
			},
		})

		r := &MilestoneReconciler{
			Client: mgrClient,
			Scheme: k8sClient.Scheme(),
			Deps: PlannerReconcilerDeps{
				Dispatcher:     &stubDispatcher{},
				EnvReader:      envReader,
				CredproxyImage: testCredproxyImage,
				SigningKey:     testSigningKey,
				HelmProviderDefaults: ProviderDefaults{
					Image: testSubagentImage,
				},
			},
			PlannerPool: newPlannerPoolForTest(),
			// ReporterImage deliberately empty: spawnReporterIfNeeded returns
			// (true, nil) → isFirstCompletion=true on every call without a PVC.
		}

		// First call: ADOPT-02 — accrual.
		_, err := r.handleJobCompletion(ctx, ms, nil)
		Expect(err).NotTo(HaveOccurred())

		expectedJobName := fmt.Sprintf("tide-milestone-%s-1", ms.UID)

		// ADOPT-02: Project budget increased and milestone marker is set.
		Eventually(func(g Gomega) {
			proj := refetchProject(ctx, crMSProjName)
			g.Expect(proj.Status.Budget.CostSpentCents).To(
				BeNumerically("==", costCents),
				"ADOPT-02: CostSpentCents must reflect milestone planner spend after first rollup")
			g.Expect(proj.Status.Budget.TokensSpent).To(
				BeNumerically(">=", inputTokens),
				"ADOPT-02: TokensSpent must include milestone planner input tokens")
		}, 5*time.Second, 100*time.Millisecond).Should(Succeed())

		Eventually(func(g Gomega) {
			var fresh tideprojectv1alpha3.Milestone
			g.Expect(mgrClient.Get(ctx, types.NamespacedName{Name: crMSName, Namespace: "default"}, &fresh)).To(Succeed())
			g.Expect(fresh.Status.MilestoneRolledUpUID).To(
				Equal(expectedJobName),
				"ADOPT-02: MilestoneRolledUpUID must be set to the planner Job name")
		}, 5*time.Second, 100*time.Millisecond).Should(Succeed())

		// Capture cost and reload ms with the marker already set.
		proj := refetchProject(ctx, crMSProjName)
		costBefore := proj.Status.Budget.CostSpentCents
		Expect(mgrClient.Get(ctx, types.NamespacedName{Name: crMSName, Namespace: "default"}, ms)).To(Succeed())

		// Second call: ADOPT-04 — marker prevents double-count.
		// isFirstCompletion=true (ReporterImage="") but MilestoneRolledUpUID==jobName → skipped.
		_, err = r.handleJobCompletion(ctx, ms, nil)
		Expect(err).NotTo(HaveOccurred())

		Consistently(func(g Gomega) {
			proj := refetchProject(ctx, crMSProjName)
			g.Expect(proj.Status.Budget.CostSpentCents).To(
				BeNumerically("==", costBefore),
				"ADOPT-04: CostSpentCents must NOT double-count after second post-TTL-GC completion (milestone)")
		}, 2*time.Second, 200*time.Millisecond).Should(Succeed())
	})
})

// ─── Phase level ─────────────────────────────────────────────────────────────

var _ = Describe("ChildRollupIdempotency — Phase level (ADOPT-02 + ADOPT-04)", Label("envtest", "heavy"), func() {
	ctx := context.Background()

	const (
		crPHProjName = "child-rollup-ph-proj"
		crPHMSName   = "child-rollup-ph-ms"
		crPHName     = "child-rollup-ph"
	)

	var envReader *mapEnvReader

	BeforeEach(func() {
		childRollupProject(ctx, crPHProjName)
		ms := &tideprojectv1alpha3.Milestone{
			ObjectMeta: metav1.ObjectMeta{Name: crPHMSName, Namespace: "default"},
			Spec:       tideprojectv1alpha3.MilestoneSpec{ProjectRef: crPHProjName},
		}
		Expect(k8sClient.Create(ctx, ms)).To(Succeed())
		waitForCacheSync(crPHMSName, "default", &tideprojectv1alpha3.Milestone{})
		envReader = newMapEnvReader()
	})

	AfterEach(func() {
		ph := &tideprojectv1alpha3.Phase{}
		if err := k8sClient.Get(ctx, types.NamespacedName{Name: crPHName, Namespace: "default"}, ph); err == nil {
			ph.Finalizers = nil
			_ = k8sClient.Update(ctx, ph)
			_ = k8sClient.Delete(ctx, ph)
		}
		ms := &tideprojectv1alpha3.Milestone{}
		if err := k8sClient.Get(ctx, types.NamespacedName{Name: crPHMSName, Namespace: "default"}, ms); err == nil {
			ms.Finalizers = nil
			_ = k8sClient.Update(ctx, ms)
			_ = k8sClient.Delete(ctx, ms)
		}
		cleanupChildRollupProject(ctx, crPHProjName)
	})

	It("ADOPT-02+04: phase rollup accrues on first call and is idempotent on second (TTL-GC simulation)", func() {
		ph := &tideprojectv1alpha3.Phase{
			ObjectMeta: metav1.ObjectMeta{Name: crPHName, Namespace: "default"},
			Spec:       tideprojectv1alpha3.PhaseSpec{MilestoneRef: crPHMSName},
		}
		Expect(k8sClient.Create(ctx, ph)).To(Succeed())
		waitForCacheSync(crPHName, "default", &tideprojectv1alpha3.Phase{})
		Expect(mgrClient.Get(ctx, types.NamespacedName{Name: crPHName, Namespace: "default"}, ph)).To(Succeed())

		statusPatch := client.MergeFrom(ph.DeepCopy())
		ph.Status.Phase = "Running"
		Expect(k8sClient.Status().Patch(ctx, ph, statusPatch)).To(Succeed())
		waitForChildRollupVersion(ctx, ph)

		const costCents = int64(53)
		const inputTokens = int64(2200)
		envReader.SetOut(string(ph.UID), pkgdispatch.EnvelopeOut{
			TaskUID:    string(ph.UID),
			ExitCode:   0,
			ChildCount: 0,
			Usage: pkgdispatch.Usage{
				InputTokens:        inputTokens,
				OutputTokens:       400,
				EstimatedCostCents: costCents,
			},
		})

		r := &PhaseReconciler{
			Client: mgrClient,
			Scheme: k8sClient.Scheme(),
			Deps: PlannerReconcilerDeps{
				Dispatcher:     &stubDispatcher{},
				EnvReader:      envReader,
				CredproxyImage: testCredproxyImage,
				SigningKey:     testSigningKey,
				HelmProviderDefaults: ProviderDefaults{
					Image: testSubagentImage,
				},
			},
			PlannerPool: newPlannerPoolForTest(),
			// ReporterImage empty: isFirstCompletion=true without PVC.
		}

		// Note: PhaseReconciler.resolveProject resolves the project via the Phase's
		// MilestoneRef → Milestone.Spec.ProjectRef chain. The milestone (crPHMSName)
		// points to crPHProjName via its Spec.ProjectRef, so rollup lands on that project.

		// First call: ADOPT-02.
		_, err := r.handleJobCompletion(ctx, ph, nil)
		Expect(err).NotTo(HaveOccurred())

		expectedJobName := fmt.Sprintf("tide-phase-%s-1", ph.UID)

		Eventually(func(g Gomega) {
			proj := refetchProject(ctx, crPHProjName)
			g.Expect(proj.Status.Budget.CostSpentCents).To(
				BeNumerically("==", costCents),
				"ADOPT-02: CostSpentCents must reflect phase planner spend after first rollup")
			g.Expect(proj.Status.Budget.TokensSpent).To(
				BeNumerically(">=", inputTokens),
				"ADOPT-02: TokensSpent must include phase planner input tokens")
		}, 5*time.Second, 100*time.Millisecond).Should(Succeed())

		Eventually(func(g Gomega) {
			var fresh tideprojectv1alpha3.Phase
			g.Expect(mgrClient.Get(ctx, types.NamespacedName{Name: crPHName, Namespace: "default"}, &fresh)).To(Succeed())
			g.Expect(fresh.Status.PhaseRolledUpUID).To(
				Equal(expectedJobName),
				"ADOPT-02: PhaseRolledUpUID must be set to the planner Job name")
		}, 5*time.Second, 100*time.Millisecond).Should(Succeed())

		proj := refetchProject(ctx, crPHProjName)
		costBefore := proj.Status.Budget.CostSpentCents
		Expect(mgrClient.Get(ctx, types.NamespacedName{Name: crPHName, Namespace: "default"}, ph)).To(Succeed())

		// Second call: ADOPT-04.
		_, err = r.handleJobCompletion(ctx, ph, nil)
		Expect(err).NotTo(HaveOccurred())

		Consistently(func(g Gomega) {
			proj := refetchProject(ctx, crPHProjName)
			g.Expect(proj.Status.Budget.CostSpentCents).To(
				BeNumerically("==", costBefore),
				"ADOPT-04: CostSpentCents must NOT double-count after second post-TTL-GC completion (phase)")
		}, 2*time.Second, 200*time.Millisecond).Should(Succeed())
	})
})

// ─── Plan level (D-03a — no prior marker) ────────────────────────────────────

var _ = Describe("ChildRollupIdempotency — Plan level ADOPT-02+04 (D-03a new marker)", Label("envtest", "heavy"), func() {
	ctx := context.Background()

	const (
		crPlanProjName = "child-rollup-plan-proj"
		crPlanMSName   = "child-rollup-plan-ms"
		crPlanPhName   = "child-rollup-plan-ph"
		crPlanName     = "child-rollup-plan"
	)

	var envReader *mapEnvReader

	BeforeEach(func() {
		childRollupProject(ctx, crPlanProjName)
		ms := &tideprojectv1alpha3.Milestone{
			ObjectMeta: metav1.ObjectMeta{Name: crPlanMSName, Namespace: "default"},
			Spec:       tideprojectv1alpha3.MilestoneSpec{ProjectRef: crPlanProjName},
		}
		Expect(k8sClient.Create(ctx, ms)).To(Succeed())
		waitForCacheSync(crPlanMSName, "default", &tideprojectv1alpha3.Milestone{})
		ph := &tideprojectv1alpha3.Phase{
			ObjectMeta: metav1.ObjectMeta{Name: crPlanPhName, Namespace: "default"},
			Spec:       tideprojectv1alpha3.PhaseSpec{MilestoneRef: crPlanMSName},
		}
		Expect(k8sClient.Create(ctx, ph)).To(Succeed())
		waitForCacheSync(crPlanPhName, "default", &tideprojectv1alpha3.Phase{})
		envReader = newMapEnvReader()
	})

	AfterEach(func() {
		plan := &tideprojectv1alpha3.Plan{}
		if err := k8sClient.Get(ctx, types.NamespacedName{Name: crPlanName, Namespace: "default"}, plan); err == nil {
			plan.Finalizers = nil
			_ = k8sClient.Update(ctx, plan)
			_ = k8sClient.Delete(ctx, plan)
		}
		ph := &tideprojectv1alpha3.Phase{}
		if err := k8sClient.Get(ctx, types.NamespacedName{Name: crPlanPhName, Namespace: "default"}, ph); err == nil {
			ph.Finalizers = nil
			_ = k8sClient.Update(ctx, ph)
			_ = k8sClient.Delete(ctx, ph)
		}
		ms := &tideprojectv1alpha3.Milestone{}
		if err := k8sClient.Get(ctx, types.NamespacedName{Name: crPlanMSName, Namespace: "default"}, ms); err == nil {
			ms.Finalizers = nil
			_ = k8sClient.Update(ctx, ms)
			_ = k8sClient.Delete(ctx, ms)
		}
		cleanupChildRollupProject(ctx, crPlanProjName)
	})

	It("ADOPT-02+04 (D-03a): plan rollup accrues on first call and is idempotent on second (TTL-GC simulation)", func() {
		plan := &tideprojectv1alpha3.Plan{
			ObjectMeta: metav1.ObjectMeta{Name: crPlanName, Namespace: "default"},
			Spec:       tideprojectv1alpha3.PlanSpec{PhaseRef: crPlanPhName},
		}
		Expect(k8sClient.Create(ctx, plan)).To(Succeed())
		waitForCacheSync(crPlanName, "default", &tideprojectv1alpha3.Plan{})
		Expect(mgrClient.Get(ctx, types.NamespacedName{Name: crPlanName, Namespace: "default"}, plan)).To(Succeed())

		statusPatch := client.MergeFrom(plan.DeepCopy())
		plan.Status.Phase = "Running"
		Expect(k8sClient.Status().Patch(ctx, plan, statusPatch)).To(Succeed())
		waitForChildRollupVersion(ctx, plan)

		const costCents = int64(71)
		const inputTokens = int64(3100)
		envReader.SetOut(string(plan.UID), pkgdispatch.EnvelopeOut{
			TaskUID:    string(plan.UID),
			ExitCode:   0,
			ChildCount: 0,
			Usage: pkgdispatch.Usage{
				InputTokens:        inputTokens,
				OutputTokens:       600,
				EstimatedCostCents: costCents,
			},
		})

		r := &PlanReconciler{
			Client: mgrClient,
			Scheme: k8sClient.Scheme(),
			Deps: PlannerReconcilerDeps{
				Dispatcher:     &stubDispatcher{},
				EnvReader:      envReader,
				CredproxyImage: testCredproxyImage,
				SigningKey:     testSigningKey,
				HelmProviderDefaults: ProviderDefaults{
					Image: testSubagentImage,
				},
			},
			PlannerPool: newPlannerPoolForTest(),
			// ReporterImage empty: isFirstCompletion=true without PVC.
		}

		// Note: PlanReconciler.resolveProjectForPlan resolves the project via
		// Plan.Spec.PhaseRef → Phase.Spec.MilestoneRef → Milestone.Spec.ProjectRef.
		// With the parent chain crPlanName→crPlanPhName→crPlanMSName→crPlanProjName
		// the rollup lands on crPlanProjName.

		// First call: ADOPT-02.
		_, err := r.handlePlannerJobCompletion(ctx, plan, nil)
		Expect(err).NotTo(HaveOccurred())

		expectedJobName := fmt.Sprintf("tide-plan-%s-1", plan.UID)

		// ADOPT-02: Project budget increased, plan marker set.
		Eventually(func(g Gomega) {
			proj := refetchProject(ctx, crPlanProjName)
			g.Expect(proj.Status.Budget.CostSpentCents).To(
				BeNumerically("==", costCents),
				"ADOPT-02: CostSpentCents must reflect plan planner spend after first rollup (D-03a)")
			g.Expect(proj.Status.Budget.TokensSpent).To(
				BeNumerically(">=", inputTokens),
				"ADOPT-02: TokensSpent must include plan planner input tokens")
		}, 5*time.Second, 100*time.Millisecond).Should(Succeed())

		Eventually(func(g Gomega) {
			var fresh tideprojectv1alpha3.Plan
			g.Expect(mgrClient.Get(ctx, types.NamespacedName{Name: crPlanName, Namespace: "default"}, &fresh)).To(Succeed())
			g.Expect(fresh.Status.PlanRolledUpUID).To(
				Equal(expectedJobName),
				"ADOPT-02: PlanRolledUpUID must be set to the planner Job name (D-03a new marker)")
		}, 5*time.Second, 100*time.Millisecond).Should(Succeed())

		proj := refetchProject(ctx, crPlanProjName)
		costBefore := proj.Status.Budget.CostSpentCents

		// Reload plan so it has the marker set in memory.
		Expect(mgrClient.Get(ctx, types.NamespacedName{Name: crPlanName, Namespace: "default"}, plan)).To(Succeed())

		// Second call: ADOPT-04.
		// isFirstCompletion=true (ReporterImage=""), but PlanRolledUpUID==jobName → skipped.
		_, err = r.handlePlannerJobCompletion(ctx, plan, nil)
		Expect(err).NotTo(HaveOccurred())

		Consistently(func(g Gomega) {
			proj := refetchProject(ctx, crPlanProjName)
			g.Expect(proj.Status.Budget.CostSpentCents).To(
				BeNumerically("==", costBefore),
				"ADOPT-04: CostSpentCents must NOT double-count after second post-TTL-GC completion (plan, D-03a)")
		}, 2*time.Second, 200*time.Millisecond).Should(Succeed())
	})
})

// TestPlanPlannerSettlementPrecedesReporterSpawn pins the ORDER the Plan
// settlement depends on, which TestChildPlannerRollupRecovery cannot see: it
// calls handlePlannerJobCompletion directly and repeatedly, so it proves the
// rollup never double-charges when re-run — never that the handler is still
// reachable to be re-run at all.
//
// It is not. reconcilePlannerDispatch's tasks-exist guard short-circuits ABOVE
// the Running arm, so the first Task the reporter materializes makes this
// handler unreachable for the rest of the Plan's life. (That guard placement is
// load-bearing elsewhere — moving it re-enters the handler on every Running
// reconcile and drives ChildCount succession early, which breaks the approved-
// Plan-stays-Running contract in plan_gates_test.go. The order of the writes is
// the fix, not the guard.)
//
// So every write downstream of the reporter spawn is a last chance. The planner
// settlement was downstream of it: an interrupted reconcile — a manager restart
// suffices — never entered RollUpPlannerUsage, and because it never started, no
// pending record existed for its own "any later completion or Project reconcile
// can help finish an interrupted acknowledgement" to resume. The charge was
// dropped permanently, and budget.EffectiveCaps then enforced the install-wide
// cap against an undercount.
//
// The spawn is failed here to stand in for any interruption at that seam: the
// charge must already be recorded when the point of no return is reached.
func TestPlanPlannerSettlementPrecedesReporterSpawn(t *testing.T) {
	ctx := context.Background()
	scheme := runtime.NewScheme()
	if err := batchv1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	if err := tideprojectv1alpha3.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}

	project := &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: "project", Namespace: "fixture", UID: "project-uid"}}
	ms := &tideprojectv1alpha3.Milestone{
		ObjectMeta: metav1.ObjectMeta{Name: "milestone", Namespace: "fixture", UID: "milestone-uid"},
		Spec:       tideprojectv1alpha3.MilestoneSpec{ProjectRef: project.Name}}
	ph := &tideprojectv1alpha3.Phase{
		ObjectMeta: metav1.ObjectMeta{Name: "phase", Namespace: "fixture", UID: "phase-uid"},
		Spec:       tideprojectv1alpha3.PhaseSpec{MilestoneRef: ms.Name}}
	plan := &tideprojectv1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{Name: "plan", Namespace: "fixture", UID: "plan-uid"},
		Spec:       tideprojectv1alpha3.PlanSpec{PhaseRef: ph.Name},
		Status:     tideprojectv1alpha3.PlanStatus{Phase: tideprojectv1alpha3.LevelPhaseRunning}}

	base := fake.NewClientBuilder().WithScheme(scheme).
		WithObjects(project, ms, ph, plan).
		WithStatusSubresource(project, ms, ph, plan).
		WithIndex(&tideprojectv1alpha3.Task{}, taskPlanRefIndexKey, func(obj client.Object) []string {
			return []string{obj.(*tideprojectv1alpha3.Task).Spec.PlanRef}
		}).Build()
	c := interceptor.NewClient(base, interceptor.Funcs{
		Create: func(ctx context.Context, cl client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
			if _, ok := obj.(*batchv1.Job); ok {
				return fmt.Errorf("fixture lost the reporter spawn")
			}
			return cl.Create(ctx, obj, opts...)
		},
	})

	reader := newMapEnvReader()
	reader.SetOut(string(plan.UID), pkgdispatch.EnvelopeOut{
		TaskUID: string(plan.UID),
		Usage:   pkgdispatch.Usage{InputTokens: 8, OutputTokens: 2, EstimatedCostCents: 10, CostUnknown: true}})

	r := &PlanReconciler{Client: c, Scheme: scheme,
		Deps: PlannerReconcilerDeps{EnvReader: reader, ReporterImage: "tide-reporter:test"}}
	if err := c.Get(ctx, client.ObjectKeyFromObject(plan), plan); err != nil {
		t.Fatal(err)
	}
	if _, err := r.handlePlannerJobCompletion(ctx, plan, nil); err == nil {
		t.Fatal("fixture must fail the reporter spawn so the interruption is observable")
	}

	if err := base.Get(ctx, client.ObjectKeyFromObject(project), project); err != nil {
		t.Fatal(err)
	}
	if project.Status.Budget.CostSpentCents != 10 || project.Status.Budget.TokensSpent != 10 {
		t.Fatalf("planner charge was not settled before the reporter spawn, so an interruption there drops it permanently (budget=%+v)",
			project.Status.Budget)
	}
	if err := base.Get(ctx, client.ObjectKeyFromObject(plan), plan); err != nil {
		t.Fatal(err)
	}
	if plan.Status.PlanRolledUpUID != "tide-plan-plan-uid-1" {
		t.Fatalf("settlement acknowledgement missing on the Plan: %q", plan.Status.PlanRolledUpUID)
	}
}
