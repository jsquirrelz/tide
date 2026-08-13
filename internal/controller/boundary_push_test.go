/*
Copyright 2026 TIDE Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0
*/

package controller

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
	pkggit "github.com/jsquirrelz/tide/pkg/git"
)

// Plan 04-06 Task 2: W-2 mid-stack boundary push triggers.
//
// When Milestone/Phase/Plan reconcilers reach the post-children-Succeeded
// seam (after gate-policy approval), they invoke maybeTriggerBoundaryPush
// which creates a `tide-push-<project-uid>` Job carrying the level's D-B2
// commit message.
//
// Each test exercises one reconciler at the Succeeded-transition seam,
// faking the planner Job into Completed, then asserts the push Job exists
// with the correct commit-message arg.
var _ = Describe("Up-stack reconcilers — W-2 boundary push trigger (Plan 04-06 Task 2)", Label("envtest", "phase4", "boundarypush"), func() {
	ctx := context.Background()

	// pushArgForJob fetches the named tide-push-<uid> Job and returns the
	// container Args. Used to assert the commit-message arg shape.
	pushArgForJob := func(jobName string) []string {
		var job batchv1.Job
		if err := k8sClient.Get(ctx, types.NamespacedName{Name: jobName, Namespace: "default"}, &job); err != nil {
			return nil
		}
		if len(job.Spec.Template.Spec.Containers) == 0 {
			return nil
		}
		return job.Spec.Template.Spec.Containers[0].Args
	}

	// expectPushJobWithMessage Eventually-asserts a push Job exists for the
	// given Project UID and its container Args carry the expected
	// --commit-message=<text> arg.
	expectPushJobWithMessage := func(projectUID types.UID, expectedMessage string) {
		pushJobName := fmt.Sprintf("tide-push-%s", projectUID)
		Eventually(func(g Gomega) {
			args := pushArgForJob(pushJobName)
			g.Expect(args).NotTo(BeEmpty(), "expected push Job %s to exist", pushJobName)
			found := slices.Contains(args, "--commit-message="+expectedMessage)
			g.Expect(found).To(BeTrue(),
				"expected push Job args to contain --commit-message=%q; got: %s",
				expectedMessage, strings.Join(args, " "))
		}, 5*time.Second, 100*time.Millisecond).Should(Succeed())
	}

	cleanupBP := func(names ...string) {
		// Delete any push Jobs first so reused project UIDs don't collide.
		var jobs batchv1.JobList
		_ = k8sClient.List(ctx, &jobs, client.InNamespace("default"))
		for i := range jobs.Items {
			j := jobs.Items[i]
			_ = k8sClient.Delete(ctx, &j)
		}
		for _, n := range names {
			ms := &tideprojectv1alpha3.Milestone{}
			if err := k8sClient.Get(ctx, types.NamespacedName{Name: n, Namespace: "default"}, ms); err == nil {
				ms.Finalizers = nil
				_ = k8sClient.Update(ctx, ms)
				_ = k8sClient.Delete(ctx, ms)
			}
			ph := &tideprojectv1alpha3.Phase{}
			if err := k8sClient.Get(ctx, types.NamespacedName{Name: n, Namespace: "default"}, ph); err == nil {
				ph.Finalizers = nil
				_ = k8sClient.Update(ctx, ph)
				_ = k8sClient.Delete(ctx, ph)
			}
			pl := &tideprojectv1alpha3.Plan{}
			if err := k8sClient.Get(ctx, types.NamespacedName{Name: n, Namespace: "default"}, pl); err == nil {
				pl.Finalizers = nil
				_ = k8sClient.Update(ctx, pl)
				_ = k8sClient.Delete(ctx, pl)
			}
			// CR-03 fix: also clean up child Tasks created to satisfy BoundaryDetected.
			tsk := &tideprojectv1alpha3.Task{}
			if err := k8sClient.Get(ctx, types.NamespacedName{Name: n, Namespace: "default"}, tsk); err == nil {
				tsk.Finalizers = nil
				_ = k8sClient.Update(ctx, tsk)
				_ = k8sClient.Delete(ctx, tsk)
			}
			proj := &tideprojectv1alpha3.Project{}
			if err := k8sClient.Get(ctx, types.NamespacedName{Name: n, Namespace: "default"}, proj); err == nil {
				proj.Finalizers = nil
				_ = k8sClient.Update(ctx, proj)
				_ = k8sClient.Delete(ctx, proj)
			}
		}
	}

	makeProjectForBP := func(name string, gates tideprojectv1alpha3.Gates) *tideprojectv1alpha3.Project {
		proj := &tideprojectv1alpha3.Project{
			ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default"},
			Spec: tideprojectv1alpha3.ProjectSpec{SchemaRevision: "v1alpha3",
				TargetRepo: "https://github.com/example/test.git",
				Git: &tideprojectv1alpha3.GitConfig{
					RepoURL:        "https://github.com/example/test.git",
					CredsSecretRef: "test-creds",
				},
				Gates: gates,
			},
		}
		Expect(k8sClient.Create(ctx, proj)).To(Succeed())
		waitForCacheSync(name, "default", &tideprojectv1alpha3.Project{})

		// Stamp the BranchName so push-job dispatch picks a non-empty branch.
		var got tideprojectv1alpha3.Project
		Expect(k8sClient.Get(ctx, types.NamespacedName{Name: name, Namespace: "default"}, &got)).To(Succeed())
		patch := client.MergeFrom(got.DeepCopy())
		got.Status.Git.BranchName = "tide/run-" + name + "-1747200000"
		Expect(k8sClient.Status().Patch(ctx, &got, patch)).To(Succeed())
		return &got
	}

	// CR-03 fix: the boundary-push trigger is now gated by
	// gates.BoundaryDetected which requires the parent's children to be
	// Status.Phase=Succeeded *and* metav1.IsControlledBy(child, parent).
	// makeSucceededChild creates a controller-owned child CRD of the given
	// kind under the parent, patches its Status.Phase=Succeeded, and waits
	// for the cache to observe both the create and the status patch so
	// BoundaryDetected returns true on the next reconcile.
	makeSucceededChildPhase := func(name, msName string, msParent client.Object) {
		ph := &tideprojectv1alpha3.Phase{
			ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default"},
			Spec:       tideprojectv1alpha3.PhaseSpec{MilestoneRef: msName},
		}
		t := true
		ph.OwnerReferences = []metav1.OwnerReference{{
			APIVersion:         tideprojectv1alpha3.GroupVersion.String(),
			Kind:               "Milestone",
			Name:               msParent.GetName(),
			UID:                msParent.GetUID(),
			Controller:         &t,
			BlockOwnerDeletion: &t,
		}}
		Expect(k8sClient.Create(ctx, ph)).To(Succeed())
		waitForCacheSync(name, "default", &tideprojectv1alpha3.Phase{})
		var got tideprojectv1alpha3.Phase
		Expect(k8sClient.Get(ctx, types.NamespacedName{Name: name, Namespace: "default"}, &got)).To(Succeed())
		patch := client.MergeFrom(got.DeepCopy())
		got.Status.Phase = "Succeeded"
		Expect(k8sClient.Status().Patch(ctx, &got, patch)).To(Succeed())
		Eventually(func() string {
			var g tideprojectv1alpha3.Phase
			if err := k8sClient.Get(ctx, types.NamespacedName{Name: name, Namespace: "default"}, &g); err != nil {
				return ""
			}
			return g.Status.Phase
		}, 5*time.Second, 50*time.Millisecond).Should(Equal("Succeeded"))
	}

	makeSucceededChildPlan := func(name, phName string, phParent client.Object) {
		pl := &tideprojectv1alpha3.Plan{
			ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default"},
			Spec:       tideprojectv1alpha3.PlanSpec{PhaseRef: phName},
		}
		t := true
		pl.OwnerReferences = []metav1.OwnerReference{{
			APIVersion:         tideprojectv1alpha3.GroupVersion.String(),
			Kind:               "Phase",
			Name:               phParent.GetName(),
			UID:                phParent.GetUID(),
			Controller:         &t,
			BlockOwnerDeletion: &t,
		}}
		Expect(k8sClient.Create(ctx, pl)).To(Succeed())
		waitForCacheSync(name, "default", &tideprojectv1alpha3.Plan{})
		var got tideprojectv1alpha3.Plan
		Expect(k8sClient.Get(ctx, types.NamespacedName{Name: name, Namespace: "default"}, &got)).To(Succeed())
		patch := client.MergeFrom(got.DeepCopy())
		got.Status.Phase = "Succeeded"
		Expect(k8sClient.Status().Patch(ctx, &got, patch)).To(Succeed())
		Eventually(func() string {
			var g tideprojectv1alpha3.Plan
			if err := k8sClient.Get(ctx, types.NamespacedName{Name: name, Namespace: "default"}, &g); err != nil {
				return ""
			}
			return g.Status.Phase
		}, 5*time.Second, 50*time.Millisecond).Should(Equal("Succeeded"))
	}

	// makeSucceededChildTask is NOT defined: plan_controller does not gate
	// on BoundaryDetected (see fix-note in plan_controller.go), so Test 3
	// does not need to pre-create a Succeeded child Task.

	Describe("Test 1: Milestone boundary dispatches `tide: milestone <name> authored`", func() {
		const projectName = "bp-proj-ms"
		const msName = "bp-ms-1"
		AfterEach(func() {
			// CR-03 fix: child Phase added to satisfy BoundaryDetected.
			cleanupBP(projectName, msName, msName+"-child")
		})

		It("creates a tide-push-<project-uid> Job with the milestone D-B2 message", func() {
			proj := makeProjectForBP(projectName, tideprojectv1alpha3.Gates{Milestone: "auto"})

			// Create Milestone with parent ref to Project.
			ms := &tideprojectv1alpha3.Milestone{
				ObjectMeta: metav1.ObjectMeta{Name: msName, Namespace: "default"},
				Spec:       tideprojectv1alpha3.MilestoneSpec{ProjectRef: projectName},
			}
			Expect(k8sClient.Create(ctx, ms)).To(Succeed())
			waitForCacheSync(msName, "default", &tideprojectv1alpha3.Milestone{})

			envReader := newMapEnvReader()
			r := &MilestoneReconciler{
				Client: k8sClient,
				Scheme: k8sClient.Scheme(),
				Deps: PlannerReconcilerDeps{
					Dispatcher:     &stubDispatcher{},
					EnvReader:      envReader,
					CredproxyImage: testCredproxyImage,
					SigningKey:     testSigningKey,
					TidePushImage:  "ghcr.io/jsquirrelz/tide-push:test",
					HelmProviderDefaults: ProviderDefaults{
						Image: testSubagentImage,
					},
				},
				PlannerPool: newPlannerPoolForTest(),
			}

			Expect(reconcileWithRetry(r.Reconcile, types.NamespacedName{Name: msName, Namespace: "default"}, 5)).To(Succeed())

			// Get Milestone UID + set envelope-out, mark planner Job Succeeded.
			var got tideprojectv1alpha3.Milestone
			Expect(mgrClient.Get(ctx, types.NamespacedName{Name: msName, Namespace: "default"}, &got)).To(Succeed())
			// Plan 09-08: ChildCount=1 so the ChildCount gate expects 1 child Phase
			// before allowing succession. Without it the gate treats the milestone as a
			// leaf and Succeeds immediately without triggering the boundary push.
			envReader.SetOut(string(got.UID), pkgdispatch.EnvelopeOut{
				TaskUID:    string(got.UID),
				ExitCode:   0,
				ChildCount: 1,
			})
			plannerJobName := fmt.Sprintf("tide-milestone-%s-1", got.UID)
			Expect(makeFakeJobTerminal(ctx, mgrClient, plannerJobName, "default", true)).To(Succeed())

			// CR-03 fix: create a Succeeded child Phase so gates.BoundaryDetected
			// returns true (the boundary push trigger is now gated on all-children-
			// Succeeded). Owner ref points at the Milestone we just fetched.
			makeSucceededChildPhase(msName+"-child", msName, &got)

			Expect(reconcileWithRetry(r.Reconcile, types.NamespacedName{Name: msName, Namespace: "default"}, 3)).To(Succeed())

			// Push Job named `tide-push-<project-uid>` should exist with
			// commit-message `tide: milestone bp-ms-1 authored`.
			expectPushJobWithMessage(proj.UID, "tide: milestone "+msName+" authored")
		})
	})

	Describe("Test 2: Phase boundary dispatches `tide: phase <name> authored`", func() {
		const projectName = "bp-proj-ph"
		const msName = "bp-ms-ph-parent"
		const phaseName = "bp-ph-1"
		AfterEach(func() {
			// CR-03 fix: child Plan added to satisfy BoundaryDetected.
			cleanupBP(projectName, msName, phaseName, phaseName+"-child")
		})

		It("creates a tide-push-<project-uid> Job with the phase D-B2 message", func() {
			proj := makeProjectForBP(projectName, tideprojectv1alpha3.Gates{Phase: "auto"})

			ms := &tideprojectv1alpha3.Milestone{
				ObjectMeta: metav1.ObjectMeta{Name: msName, Namespace: "default"},
				Spec:       tideprojectv1alpha3.MilestoneSpec{ProjectRef: projectName},
			}
			Expect(k8sClient.Create(ctx, ms)).To(Succeed())
			waitForCacheSync(msName, "default", &tideprojectv1alpha3.Milestone{})

			ph := &tideprojectv1alpha3.Phase{
				ObjectMeta: metav1.ObjectMeta{Name: phaseName, Namespace: "default"},
				Spec:       tideprojectv1alpha3.PhaseSpec{MilestoneRef: msName},
			}
			Expect(k8sClient.Create(ctx, ph)).To(Succeed())
			waitForCacheSync(phaseName, "default", &tideprojectv1alpha3.Phase{})

			envReader := newMapEnvReader()
			r := &PhaseReconciler{
				Client: k8sClient,
				Scheme: k8sClient.Scheme(),
				Deps: PlannerReconcilerDeps{
					Dispatcher:     &stubDispatcher{},
					EnvReader:      envReader,
					CredproxyImage: testCredproxyImage,
					SigningKey:     testSigningKey,
					TidePushImage:  "ghcr.io/jsquirrelz/tide-push:test",
					HelmProviderDefaults: ProviderDefaults{
						Image: testSubagentImage,
					},
				},
				PlannerPool: newPlannerPoolForTest(),
			}

			Expect(reconcileWithRetry(r.Reconcile, types.NamespacedName{Name: phaseName, Namespace: "default"}, 5)).To(Succeed())

			var got tideprojectv1alpha3.Phase
			Expect(mgrClient.Get(ctx, types.NamespacedName{Name: phaseName, Namespace: "default"}, &got)).To(Succeed())
			// Plan 09-08: ChildCount=1 so the ChildCount gate expects 1 child Plan.
			envReader.SetOut(string(got.UID), pkgdispatch.EnvelopeOut{
				TaskUID:    string(got.UID),
				ExitCode:   0,
				ChildCount: 1,
			})
			plannerJobName := fmt.Sprintf("tide-phase-%s-1", got.UID)
			Expect(makeFakeJobTerminal(ctx, mgrClient, plannerJobName, "default", true)).To(Succeed())

			// CR-03 fix: create a Succeeded child Plan so BoundaryDetected returns true.
			makeSucceededChildPlan(phaseName+"-child", phaseName, &got)

			Expect(reconcileWithRetry(r.Reconcile, types.NamespacedName{Name: phaseName, Namespace: "default"}, 3)).To(Succeed())

			expectPushJobWithMessage(proj.UID, "tide: phase "+phaseName+" authored")
		})
	})

	Describe("Test 3: Plan boundary dispatches `tide: plan <name> authored + executed`", func() {
		const projectName = "bp-proj-pl"
		const msName = "bp-ms-pl-parent"
		const phaseName = "bp-ph-pl-parent"
		const planName = "bp-pl-1"
		AfterEach(func() {
			cleanupBP(projectName, msName, phaseName, planName)
		})

		// CR-03 note: plan_controller does NOT gate the boundary push on
		// gates.BoundaryDetected (see fix-note in plan_controller.go) because
		// the structural reconcile flow makes handlePlannerJobCompletion
		// unreachable once children exist. This test therefore exercises the
		// original semantic — push fires on planner-Job-terminal, no child
		// Tasks pre-existing. The milestone + phase tests above DO pre-create
		// Succeeded children to exercise the new BoundaryDetected gate.
		It("creates a tide-push-<project-uid> Job with the plan D-B2 message (with '+ executed' suffix)", func() {
			proj := makeProjectForBP(projectName, tideprojectv1alpha3.Gates{Plan: "auto"})
			ms := &tideprojectv1alpha3.Milestone{
				ObjectMeta: metav1.ObjectMeta{Name: msName, Namespace: "default"},
				Spec:       tideprojectv1alpha3.MilestoneSpec{ProjectRef: projectName},
			}
			Expect(k8sClient.Create(ctx, ms)).To(Succeed())
			waitForCacheSync(msName, "default", &tideprojectv1alpha3.Milestone{})

			ph := &tideprojectv1alpha3.Phase{
				ObjectMeta: metav1.ObjectMeta{Name: phaseName, Namespace: "default"},
				Spec:       tideprojectv1alpha3.PhaseSpec{MilestoneRef: msName},
			}
			Expect(k8sClient.Create(ctx, ph)).To(Succeed())
			waitForCacheSync(phaseName, "default", &tideprojectv1alpha3.Phase{})

			plan := &tideprojectv1alpha3.Plan{
				ObjectMeta: metav1.ObjectMeta{Name: planName, Namespace: "default"},
				Spec:       tideprojectv1alpha3.PlanSpec{PhaseRef: phaseName},
			}
			Expect(k8sClient.Create(ctx, plan)).To(Succeed())
			waitForCacheSync(planName, "default", &tideprojectv1alpha3.Plan{})

			envReader := newMapEnvReader()
			r := &PlanReconciler{
				Client: mgrClient,
				Scheme: k8sClient.Scheme(),
				Deps: PlannerReconcilerDeps{
					Dispatcher:     &stubDispatcher{},
					EnvReader:      envReader,
					CredproxyImage: testCredproxyImage,
					SigningKey:     testSigningKey,
					TidePushImage:  "ghcr.io/jsquirrelz/tide-push:test",
					HelmProviderDefaults: ProviderDefaults{
						Image: testSubagentImage,
					},
				},
				PlannerPool: newPlannerPoolForTest(),
			}

			Expect(reconcileWithRetry(r.Reconcile, types.NamespacedName{Name: planName, Namespace: "default"}, 5)).To(Succeed())

			var got tideprojectv1alpha3.Plan
			Expect(mgrClient.Get(ctx, types.NamespacedName{Name: planName, Namespace: "default"}, &got)).To(Succeed())
			envReader.SetOut(string(got.UID), pkgdispatch.EnvelopeOut{
				TaskUID:  string(got.UID),
				ExitCode: 0,
			})
			plannerJobName := fmt.Sprintf("tide-plan-%s-1", got.UID)
			Expect(makeFakeJobTerminal(ctx, mgrClient, plannerJobName, "default", true)).To(Succeed())

			Expect(reconcileWithRetry(r.Reconcile, types.NamespacedName{Name: planName, Namespace: "default"}, 3)).To(Succeed())

			expectPushJobWithMessage(proj.UID, "tide: plan "+planName+" authored + executed")
		})
	})

	Describe("Test 4: idempotent — AlreadyExists tolerated", func() {
		const projectName = "bp-proj-idem"
		const msName = "bp-ms-idem"
		AfterEach(func() {
			// CR-03 fix: child Phase added to satisfy BoundaryDetected.
			cleanupBP(projectName, msName, msName+"-child")
		})

		It("a second reconcile after the push Job already exists does not panic and does not duplicate", func() {
			proj := makeProjectForBP(projectName, tideprojectv1alpha3.Gates{Milestone: "auto"})

			ms := &tideprojectv1alpha3.Milestone{
				ObjectMeta: metav1.ObjectMeta{Name: msName, Namespace: "default"},
				Spec:       tideprojectv1alpha3.MilestoneSpec{ProjectRef: projectName},
			}
			Expect(k8sClient.Create(ctx, ms)).To(Succeed())
			waitForCacheSync(msName, "default", &tideprojectv1alpha3.Milestone{})

			envReader := newMapEnvReader()
			r := &MilestoneReconciler{
				Client: k8sClient,
				Scheme: k8sClient.Scheme(),
				Deps: PlannerReconcilerDeps{
					Dispatcher:     &stubDispatcher{},
					EnvReader:      envReader,
					CredproxyImage: testCredproxyImage,
					SigningKey:     testSigningKey,
					TidePushImage:  "ghcr.io/jsquirrelz/tide-push:test",
					HelmProviderDefaults: ProviderDefaults{
						Image: testSubagentImage,
					},
				},
				PlannerPool: newPlannerPoolForTest(),
			}
			Expect(reconcileWithRetry(r.Reconcile, types.NamespacedName{Name: msName, Namespace: "default"}, 5)).To(Succeed())

			var got tideprojectv1alpha3.Milestone
			Expect(mgrClient.Get(ctx, types.NamespacedName{Name: msName, Namespace: "default"}, &got)).To(Succeed())
			// Plan 09-08: ChildCount=1 so the ChildCount gate expects 1 child Phase.
			envReader.SetOut(string(got.UID), pkgdispatch.EnvelopeOut{TaskUID: string(got.UID), ExitCode: 0, ChildCount: 1})
			Expect(makeFakeJobTerminal(ctx, mgrClient, fmt.Sprintf("tide-milestone-%s-1", got.UID), "default", true)).To(Succeed())

			// CR-03 fix: create a Succeeded child Phase so BoundaryDetected returns true.
			makeSucceededChildPhase(msName+"-child", msName, &got)

			// First reconcile pass — push Job created.
			Expect(reconcileWithRetry(r.Reconcile, types.NamespacedName{Name: msName, Namespace: "default"}, 3)).To(Succeed())
			expectPushJobWithMessage(proj.UID, "tide: milestone "+msName+" authored")

			// Second pass — must not error on AlreadyExists.
			Expect(reconcileWithRetry(r.Reconcile, types.NamespacedName{Name: msName, Namespace: "default"}, 3)).To(Succeed())
		})
	})

	Describe("Test 6: reject short-circuit skips push", func() {
		const projectName = "bp-proj-rej"
		const msName = "bp-ms-rej"
		AfterEach(func() {
			cleanupBP(projectName, msName)
		})

		It("Project has reject annotation: push Job is NOT created", Label("heavy"), func() {
			proj := makeProjectForBP(projectName, tideprojectv1alpha3.Gates{Milestone: "auto"})

			// Apply reject annotation on Project.
			var pp tideprojectv1alpha3.Project
			Expect(mgrClient.Get(ctx, types.NamespacedName{Name: projectName, Namespace: "default"}, &pp)).To(Succeed())
			patch := client.MergeFrom(pp.DeepCopy())
			if pp.Annotations == nil {
				pp.Annotations = map[string]string{}
			}
			pp.Annotations["tideproject.k8s/reject"] = "operator halted"
			Expect(k8sClient.Patch(ctx, &pp, patch)).To(Succeed())

			ms := &tideprojectv1alpha3.Milestone{
				ObjectMeta: metav1.ObjectMeta{Name: msName, Namespace: "default"},
				Spec:       tideprojectv1alpha3.MilestoneSpec{ProjectRef: projectName},
			}
			Expect(k8sClient.Create(ctx, ms)).To(Succeed())
			waitForCacheSync(msName, "default", &tideprojectv1alpha3.Milestone{})

			envReader := newMapEnvReader()
			r := &MilestoneReconciler{
				Client: k8sClient,
				Scheme: k8sClient.Scheme(),
				Deps: PlannerReconcilerDeps{
					Dispatcher:     &stubDispatcher{},
					EnvReader:      envReader,
					CredproxyImage: testCredproxyImage,
					SigningKey:     testSigningKey,
					TidePushImage:  "ghcr.io/jsquirrelz/tide-push:test",
					HelmProviderDefaults: ProviderDefaults{
						Image: testSubagentImage,
					},
				},
				PlannerPool: newPlannerPoolForTest(),
			}
			// D-05 dispatch-entry hold fires before Job creation — the reconciler parks the
			// Milestone with RejectedByUser condition and no planner Job is created.
			Expect(reconcileWithRetry(r.Reconcile, types.NamespacedName{Name: msName, Namespace: "default"}, 5)).To(Succeed())

			// Push Job must NOT exist (Milestone is parked by dispatch-entry hold; boundary push never fires).
			pushJobName := fmt.Sprintf("tide-push-%s", proj.UID)
			Consistently(func() error {
				var j batchv1.Job
				err := k8sClient.Get(ctx, types.NamespacedName{Name: pushJobName, Namespace: "default"}, &j)
				if err == nil {
					return fmt.Errorf("push Job %s exists when reject should have short-circuited", pushJobName)
				}
				if !apierrors.IsNotFound(err) {
					return err
				}
				return nil
			}, 2*time.Second, 100*time.Millisecond).Should(Succeed())
		})
	})
})

// Phase 34 plan 34-04 Task 1: triggerBoundaryPush cumulative set (D-03/D-07)
// + single-flight gate (D-02), tested directly against the shared function
// rather than through a specific level reconciler.
var _ = Describe("triggerBoundaryPush — cumulative set + D-02 gate (Phase 34)", Label("envtest", "phase34", "boundarypush"), func() {
	ctx := context.Background()

	makeProjectTBP := func(name string) *tideprojectv1alpha3.Project {
		proj := &tideprojectv1alpha3.Project{
			ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default"},
			Spec: tideprojectv1alpha3.ProjectSpec{SchemaRevision: "v1alpha3",
				TargetRepo: "https://github.com/example/test.git",
				Git: &tideprojectv1alpha3.GitConfig{
					RepoURL:        "https://github.com/example/test.git",
					CredsSecretRef: "test-creds",
				},
			},
		}
		Expect(k8sClient.Create(ctx, proj)).To(Succeed())
		waitForCacheSync(name, "default", &tideprojectv1alpha3.Project{})
		var got tideprojectv1alpha3.Project
		Expect(k8sClient.Get(ctx, types.NamespacedName{Name: name, Namespace: "default"}, &got)).To(Succeed())
		patch := client.MergeFrom(got.DeepCopy())
		got.Status.Git.BranchName = "tide/run-" + name + "-1747200000"
		Expect(k8sClient.Status().Patch(ctx, &got, patch)).To(Succeed())
		return &got
	}

	makeTaskTBP := func(name, projectName, phase string) *tideprojectv1alpha3.Task {
		tsk := &tideprojectv1alpha3.Task{
			ObjectMeta: metav1.ObjectMeta{
				Name:      name,
				Namespace: "default",
				Labels:    map[string]string{"tideproject.k8s/project": projectName},
			},
			Spec: tideprojectv1alpha3.TaskSpec{
				PlanRef:             "some-plan",
				FilesTouched:        []string{"f.go"},
				PromptPath:          "envelopes/x/children/task-01.json",
				DeclaredOutputPaths: []string{"f.go"},
			},
		}
		Expect(k8sClient.Create(ctx, tsk)).To(Succeed())
		waitForCacheSync(name, "default", &tideprojectv1alpha3.Task{})
		var got tideprojectv1alpha3.Task
		Expect(k8sClient.Get(ctx, types.NamespacedName{Name: name, Namespace: "default"}, &got)).To(Succeed())
		patch := client.MergeFrom(got.DeepCopy())
		got.Status.Phase = phase
		Expect(k8sClient.Status().Patch(ctx, &got, patch)).To(Succeed())
		return &got
	}

	cleanup := func(projectName string, taskNames []string, jobNames []string) {
		for _, n := range taskNames {
			// Delegates to cleanupTask (task_controller_test.go), which
			// clears taskFinalizer before deleting — a bare Delete on a
			// finalizer-carrying Task only sets deletionTimestamp and leaves
			// it listable (53-03 regression: a leaked verdict-final Task
			// pollutes any other spec's collectStageEnvelopes namespace-wide
			// List).
			cleanupTask(n)
		}
		for _, n := range jobNames {
			j := &batchv1.Job{}
			if err := k8sClient.Get(ctx, types.NamespacedName{Name: n, Namespace: "default"}, j); err == nil {
				_ = k8sClient.Delete(ctx, j)
			}
		}
		proj := &tideprojectv1alpha3.Project{}
		if err := k8sClient.Get(ctx, types.NamespacedName{Name: projectName, Namespace: "default"}, proj); err == nil {
			_ = k8sClient.Delete(ctx, proj)
		}
	}

	It("creates a push Job whose --integrate-task-branches arg carries exactly the sorted Succeeded branches", func() {
		const projectName = "tbp-cumulative"
		proj := makeProjectTBP(projectName)
		t1 := makeTaskTBP("tbp-cum-t1", projectName, "Succeeded")
		t2 := makeTaskTBP("tbp-cum-t2", projectName, "Succeeded")
		t3 := makeTaskTBP("tbp-cum-t3", projectName, "Succeeded")
		makeTaskTBP("tbp-cum-t4", projectName, "Failed")
		defer cleanup(projectName, []string{"tbp-cum-t1", "tbp-cum-t2", "tbp-cum-t3", "tbp-cum-t4"},
			[]string{fmt.Sprintf("tide-push-%s", proj.UID)})

		parent := &tideprojectv1alpha3.Milestone{ObjectMeta: metav1.ObjectMeta{Name: "tbp-cum-parent"}}
		err := triggerBoundaryPush(ctx, k8sClient, k8sClient.Scheme(), parent, proj, "milestone",
			"ghcr.io/jsquirrelz/tide-push:test", defaultSharedPVCName, ProviderDefaults{})
		Expect(err).NotTo(HaveOccurred())

		var job batchv1.Job
		Expect(k8sClient.Get(ctx, types.NamespacedName{Name: fmt.Sprintf("tide-push-%s", proj.UID), Namespace: "default"}, &job)).To(Succeed())
		args := job.Spec.Template.Spec.Containers[0].Args

		want := []string{
			pkggit.TaskBranchName(string(t1.UID)),
			pkggit.TaskBranchName(string(t2.UID)),
			pkggit.TaskBranchName(string(t3.UID)),
		}
		sort.Strings(want)
		wantArg := "--integrate-task-branches=" + strings.Join(want, ",")
		Expect(args).To(ContainElement(wantArg))
	})

	It("returns errGitWriterBusy and creates nothing when another git-writer Job is in flight", func() {
		const projectName = "tbp-busy"
		proj := makeProjectTBP(projectName)
		defer cleanup(projectName, nil, []string{"tbp-busy-other-writer"})

		otherJob := &batchv1.Job{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "tbp-busy-other-writer",
				Namespace: "default",
				Labels: map[string]string{
					gitWriterRoleLabelKey:     gitWriterRoleLabelValue,
					"tideproject.k8s/project": projectName,
				},
			},
			Spec: batchv1.JobSpec{
				Template: batchv1PodTemplateWithContainer(),
			},
		}
		Expect(k8sClient.Create(ctx, otherJob)).To(Succeed())

		parent := &tideprojectv1alpha3.Milestone{ObjectMeta: metav1.ObjectMeta{Name: "tbp-busy-parent"}}
		err := triggerBoundaryPush(ctx, k8sClient, k8sClient.Scheme(), parent, proj, "milestone",
			"ghcr.io/jsquirrelz/tide-push:test", defaultSharedPVCName, ProviderDefaults{})
		Expect(errors.Is(err, errGitWriterBusy)).To(BeTrue(), "expected errGitWriterBusy, got: %v", err)

		var job batchv1.Job
		getErr := k8sClient.Get(ctx, types.NamespacedName{Name: fmt.Sprintf("tide-push-%s", proj.UID), Namespace: "default"}, &job)
		Expect(apierrors.IsNotFound(getErr)).To(BeTrue(), "push Job must not be created while busy")
	})

	// Phase 64.1 D-02 (WR-06): the empty-vs-absent stamp distinction hangs on
	// succeededTaskBranches returning a NON-NIL slice with zero Succeeded
	// Tasks — this drives the full production chain (trigger → buildPushJob)
	// and pins the Job-side outcome: the integrated-branches annotation is
	// PRESENT with an EMPTY value, meaning "this boundary push integrated
	// zero branches". Without it, an early boundary push would carry no stamp
	// (unknown provenance), isStaleIntegrationPush could never fire, and
	// BoundaryPushed=True would latch on the subset — the live-incident shape
	// this phase closes.
	It("stamps a PRESENT empty-value integrated-branches annotation when zero Tasks have Succeeded", func() {
		const projectName = "tbp-empty-stamp"
		proj := makeProjectTBP(projectName)
		pushJobName := fmt.Sprintf("tide-push-%s", proj.UID)
		defer cleanup(projectName, nil, []string{pushJobName})

		parent := &tideprojectv1alpha3.Milestone{ObjectMeta: metav1.ObjectMeta{Name: "tbp-empty-parent"}}
		Expect(triggerBoundaryPush(ctx, k8sClient, k8sClient.Scheme(), parent, proj, "milestone",
			"ghcr.io/jsquirrelz/tide-push:test", defaultSharedPVCName, ProviderDefaults{})).To(Succeed())

		var job batchv1.Job
		Expect(k8sClient.Get(ctx, types.NamespacedName{Name: pushJobName, Namespace: "default"}, &job)).To(Succeed())
		val, ok := job.Annotations[integratedBranchesAnnotation]
		Expect(ok).To(BeTrue(),
			"a boundary push with zero Succeeded Tasks must still carry the integrated-branches stamp — absence reads as unknown provenance and disarms isStaleIntegrationPush")
		Expect(val).To(Equal(""), "the zero-Succeeded stamp value is the empty string")
	})

	It("is idempotent when only its own deterministic Job pre-exists", func() {
		const projectName = "tbp-idempotent"
		proj := makeProjectTBP(projectName)
		pushJobName := fmt.Sprintf("tide-push-%s", proj.UID)
		defer cleanup(projectName, nil, []string{pushJobName})

		parent := &tideprojectv1alpha3.Milestone{ObjectMeta: metav1.ObjectMeta{Name: "tbp-idem-parent"}}
		Expect(triggerBoundaryPush(ctx, k8sClient, k8sClient.Scheme(), parent, proj, "milestone",
			"ghcr.io/jsquirrelz/tide-push:test", defaultSharedPVCName, ProviderDefaults{})).To(Succeed())

		// Second call: the Job already exists (deterministic name) — must
		// return nil without erroring, and must NOT be blocked by its own
		// Job showing up in the D-02 gate (self-exclusion, Pitfall 7).
		err := triggerBoundaryPush(ctx, k8sClient, k8sClient.Scheme(), parent, proj, "milestone",
			"ghcr.io/jsquirrelz/tide-push:test", defaultSharedPVCName, ProviderDefaults{})
		Expect(err).NotTo(HaveOccurred())
	})

	It("creates its own boundary Job carrying --integrate-task-branches even when an artifact-stage push Job already exists", func() {
		const projectName = "tbp-artifact-collision"
		proj := makeProjectTBP(projectName)
		t1 := makeTaskTBP("tbp-ac-t1", projectName, "Succeeded")
		boundaryJobName := fmt.Sprintf("tide-push-%s", proj.UID)
		artifactJobName := artifactPushJobName(proj.UID)
		defer cleanup(projectName, []string{"tbp-ac-t1"}, []string{boundaryJobName, artifactJobName})

		// A TERMINAL artifact-stage push Job already exists (Status
		// JobComplete=True, so the D-02 in-flight gate does not count it) —
		// this is Phase 64.1 D-01's collision fixture: an artifact-only push
		// must never make the boundary push think its own work is covered.
		artifactJob := &batchv1.Job{
			ObjectMeta: metav1.ObjectMeta{
				Name:      artifactJobName,
				Namespace: "default",
				Labels: map[string]string{
					gitWriterRoleLabelKey:     gitWriterRoleLabelValue,
					"tideproject.k8s/project": projectName,
				},
			},
			Spec: batchv1.JobSpec{
				Template: batchv1PodTemplateWithContainer(),
			},
		}
		Expect(k8sClient.Create(ctx, artifactJob)).To(Succeed())
		now := metav1.Now()
		artifactJob.Status.StartTime = &now
		artifactJob.Status.Succeeded = 1
		artifactJob.Status.CompletionTime = &now
		artifactJob.Status.Conditions = []batchv1.JobCondition{
			{Type: batchv1.JobSuccessCriteriaMet, Status: corev1.ConditionTrue, LastTransitionTime: now, Reason: "CompletionsReached"},
			{Type: batchv1.JobComplete, Status: corev1.ConditionTrue, LastTransitionTime: now, Reason: "CompletionsReached"},
		}
		Expect(k8sClient.Status().Update(ctx, artifactJob)).To(Succeed())

		parent := &tideprojectv1alpha3.Milestone{ObjectMeta: metav1.ObjectMeta{Name: "tbp-ac-parent"}}
		err := triggerBoundaryPush(ctx, k8sClient, k8sClient.Scheme(), parent, proj, "milestone",
			"ghcr.io/jsquirrelz/tide-push:test", defaultSharedPVCName, ProviderDefaults{})
		Expect(err).NotTo(HaveOccurred())

		var boundaryJob batchv1.Job
		Expect(k8sClient.Get(ctx, types.NamespacedName{Name: boundaryJobName, Namespace: "default"}, &boundaryJob)).To(Succeed())
		wantArg := "--integrate-task-branches=" + pkggit.TaskBranchName(string(t1.UID))
		Expect(boundaryJob.Spec.Template.Spec.Containers[0].Args).To(ContainElement(wantArg))
	})
})

// batch1PodTemplateWithContainer returns a minimal valid PodTemplateSpec for
// synthetic git-writer Job fixtures in this file.
func batchv1PodTemplateWithContainer() corev1.PodTemplateSpec {
	return corev1.PodTemplateSpec{
		Spec: corev1.PodSpec{
			RestartPolicy: corev1.RestartPolicyNever,
			Containers:    []corev1.Container{{Name: "push", Image: "ghcr.io/jsquirrelz/tide-push:test"}},
		},
	}
}
