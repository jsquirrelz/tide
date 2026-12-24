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
	"fmt"
	"regexp"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

// ensurePVC creates a bound PVC if it doesn't already exist.
func ensurePVC(ctx context.Context, name, ns string) {
	var pvc corev1.PersistentVolumeClaim
	err := k8sClient.Get(ctx, types.NamespacedName{Name: name, Namespace: ns}, &pvc)
	if err == nil {
		return // already exists
	}
	if !apierrors.IsNotFound(err) {
		Expect(err).NotTo(HaveOccurred())
	}
	makeTestBoundPVC(ctx, name, ns)
}

var _ = Describe("ProjectReconciler — Stage workspace run branch", Label("envtest", "phase3"), func() {
	const projectName = "test-proj-phase3"
	const pvcName = "tide-projects-phase3"
	ctx := context.Background()

	BeforeEach(func() {
		// PVC may already exist from a previous test in this suite; check first.
		var existing batchv1.JobList
		_ = existing
		// Look for the PVC directly via the dynamic client; create only if absent.
		ensurePVC(ctx, pvcName, "default")
	})

	AfterEach(func() {
		p := &tideprojectv1alpha3.Project{}
		if err := k8sClient.Get(ctx, types.NamespacedName{Name: projectName, Namespace: "default"}, p); err == nil {
			p.Finalizers = nil
			_ = k8sClient.Update(ctx, p)
			_ = k8sClient.Delete(ctx, p)
		}
		// Cleanup any Jobs.
		var jobs batchv1.JobList
		_ = k8sClient.List(ctx, &jobs, client.InNamespace("default"))
		for i := range jobs.Items {
			j := jobs.Items[i]
			_ = k8sClient.Delete(ctx, &j)
		}
		// PVC cleanup: best-effort; tests reuse the PVC across BeforeEach.
	})

	It("Test 1: branch-name init sets Status.Git.BranchName to tide/run-<name>-<unix>", func() {
		proj := &tideprojectv1alpha3.Project{
			ObjectMeta: metav1.ObjectMeta{Name: projectName, Namespace: "default", Labels: map[string]string{"test.tideproject.k8s/schema-only": "true"}},
			Spec: tideprojectv1alpha3.ProjectSpec{SchemaRevision: "v1alpha3", TopologyMode: tideprojectv1alpha3.TopologyModeStages,
				TargetRepo: "https://github.com/example/test.git",
				Git: &tideprojectv1alpha3.GitConfig{
					RepoURL:        "https://github.com/example/test.git",
					CredsSecretRef: "test-creds",
				},
			},
		}
		Expect(k8sClient.Create(ctx, proj)).To(Succeed())
		waitForCacheSync(projectName, "default", &tideprojectv1alpha3.Project{})

		r := &ProjectReconciler{
			Client: k8sClient,
			Scheme: k8sClient.Scheme(),
			Deps: PlannerReconcilerDeps{
				Dispatcher:    &stubDispatcher{},
				TidePushImage: "ghcr.io/jsquirrelz/tide-push:test",
			},
			MaxConcurrentReconciles: 1,
			SharedPVCName:           pvcName,
		}

		// Drive reconciles through workspace bootstrap, succeeding the init Job
		// so the reconciler stamps the run branch.
		for range 8 {
			_, err := r.Reconcile(ctx, reconcile.Request{NamespacedName: types.NamespacedName{Name: projectName, Namespace: "default"}})
			if err != nil {
				if !apierrors.IsConflict(err) {
					Expect(err).NotTo(HaveOccurred())
				}
			}
			// On a particular pass, the init Job should exist — patch it to Succeeded.
			var p tideprojectv1alpha3.Project
			if err := k8sClient.Get(ctx, types.NamespacedName{Name: projectName, Namespace: "default"}, &p); err == nil {
				initJobName := fmt.Sprintf("tide-init-%s", p.UID)
				var job batchv1.Job
				if err := k8sClient.Get(ctx, types.NamespacedName{Name: initJobName, Namespace: "default"}, &job); err == nil {
					if !isJobSucceeded(&job) {
						_ = makeFakeJobTerminal(ctx, k8sClient, initJobName, "default", true)
					}
				}
			}
		}

		// Verify Status.Git.BranchName is set.
		Eventually(func(g Gomega) {
			var got tideprojectv1alpha3.Project
			g.Expect(k8sClient.Get(ctx, types.NamespacedName{Name: projectName, Namespace: "default"}, &got)).To(Succeed())
			g.Expect(got.Status.Git.BranchName).NotTo(BeEmpty(), "Status.Git.BranchName should be set after workspace initialization")
			matched, _ := regexp.MatchString(`^tide/run-test-proj-phase3-\d+$`, got.Status.Git.BranchName)
			g.Expect(matched).To(BeTrue(), "BranchName %q should match tide/run-<name>-<unix>", got.Status.Git.BranchName)
			// Confirm no ":" (RFC3339 would inject one).
			for _, c := range got.Status.Git.BranchName {
				g.Expect(c).NotTo(Equal(':'), "BranchName must not contain ':' (refname constraint)")
			}
		}, 10*time.Second, 100*time.Millisecond).Should(Succeed())
	})
})
